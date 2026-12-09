// Command admintool holds the few jobs done from the server itself (ported from HyperMedia's
// admintool, with HyperLocall additions):
//
//	reset          the last-resort way back into the admin console, for someone with server access
//	               (password forgotten AND phone, email and recovery codes unavailable, no other owner)
//	signal         records the result of a script (backup, restore test) for Sentinel's checks
//	restore-check  checks a freshly restored copy of the database (the weekly restore test)
//
// On the server:
//
//	docker compose exec -it api /app/admintool reset -email owner@yourdomain.in [-keep-two-step]
//	docker compose exec api /app/admintool signal -name backup -ok=true -detail "db 120 MB"
//	docker compose exec api /app/admintool restore-check -url postgres://...restore_test...
//
// reset asks for the new password (or reads ADMIN_NEW_PASSWORD), ends every session of that admin,
// and, unless -keep-two-step is given, makes them set up two-step login again. Every use of reset is
// written to the audit log.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/ops"
)

// usage is printed for a missing or unknown command.
const usage = `usage:
  admintool reset -email <admin email> [-keep-two-step]
  admintool signal -name <backup|restore_test|...> -ok=<true|false> [-detail <text>] [-value <number>]
  admintool restore-check -url <database url of the restored copy>`

// main picks the command.
func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "reset":
		fs := flag.NewFlagSet("reset", flag.ExitOnError)
		email := fs.String("email", "", "the admin's email")
		keep := fs.Bool("keep-two-step", false, "keep the current authenticator (only the password changes)")
		_ = fs.Parse(os.Args[2:])
		err = reset(strings.ToLower(strings.TrimSpace(*email)), *keep)
	case "signal":
		fs := flag.NewFlagSet("signal", flag.ExitOnError)
		name := fs.String("name", "", "signal name, e.g. backup or restore_test")
		ok := fs.Bool("ok", false, "whether the script succeeded")
		detail := fs.String("detail", "", "a short note (sizes, errors)")
		value := fs.Int64("value", 0, "a number to keep with the signal (e.g. bytes)")
		_ = fs.Parse(os.Args[2:])
		err = signal(*name, *ok, *value, *detail)
	case "restore-check":
		fs := flag.NewFlagSet("restore-check", flag.ExitOnError)
		url := fs.String("url", "", "database URL of the restored copy (never the live database)")
		_ = fs.Parse(os.Args[2:])
		err = restoreCheck(*url)
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// open connects to the live database (DATABASE_URL).
func open(ctx context.Context) (*pgxPool, error) {
	pool, err := db.Open(ctx, os.Getenv("DATABASE_URL"), 2)
	if err != nil {
		return nil, err
	}
	return &pgxPool{pool}, nil
}

// reset changes an admin's password and ends all their sessions.
func reset(email string, keepTwoStep bool) error {
	if email == "" {
		return fmt.Errorf("give the admin's email with -email")
	}
	password := os.Getenv("ADMIN_NEW_PASSWORD")
	if password == "" {
		fmt.Print("New password (it will be visible while you type; clear the screen afterwards): ")
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil {
			return fmt.Errorf("could not read the password: %w", err)
		}
		password = strings.TrimRight(line, "\r\n")
	}
	if err := auth.ValidatePassword(password); err != nil {
		return err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	p, err := open(ctx)
	if err != nil {
		return err
	}
	defer p.Close()
	return db.WithTx(ctx, p.Pool, func(tx pgx.Tx) error {
		var id string
		err := tx.QueryRow(ctx, `UPDATE admin_users SET password_hash = $2, failed_logins = 0, is_active = TRUE,
				totp_enabled = CASE WHEN $3 THEN totp_enabled ELSE FALSE END,
				totp_sealed = CASE WHEN $3 THEN totp_sealed ELSE '' END,
				totp_pending_sealed = ''
			WHERE email = $1 RETURNING id::text`, email, hash, keepTwoStep).Scan(&id)
		if db.IsNoRows(err) {
			return fmt.Errorf("no admin with email %s", email)
		}
		if err != nil {
			return err
		}
		if !keepTwoStep {
			if _, err := tx.Exec(ctx, `DELETE FROM admin_recovery_codes WHERE admin_id::text = $1`, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at = now(), revoke_reason = 'password_reset'
			WHERE subject_type = 'admin' AND subject_id::text = $1 AND revoked_at IS NULL`, id); err != nil {
			return err
		}
		host, _ := os.Hostname()
		if _, err := tx.Exec(ctx, `INSERT INTO audit_log (actor_type, actor_id, action, entity, entity_id, details, ip)
			VALUES ('system', 'admintool', 'reset_access', 'admin_user', $1, jsonb_build_object('keep_two_step', $2::bool, 'host', $3::text), '')`,
			id, keepTwoStep, host); err != nil {
			return err
		}
		fmt.Printf("Done. %s can log in with the new password", email)
		if !keepTwoStep {
			fmt.Print(" and will set up two-step login again")
		}
		fmt.Println(". All their sessions were ended.")
		return nil
	})
}

// signal records a script's result for Sentinel (ops_signals).
func signal(name string, ok bool, value int64, detail string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	p, err := open(ctx)
	if err != nil {
		return err
	}
	defer p.Close()
	if err := ops.Signal(ctx, p.Pool, name, "", ok, value, detail); err != nil {
		return err
	}
	fmt.Printf("Recorded %s ok=%v.\n", name, ok)
	return nil
}

// restoreCheck checks a restored copy: migrations present, the main tables readable and every ledger
// transaction balanced. It refuses the live database (the URL must differ from DATABASE_URL).
func restoreCheck(url string) error {
	if url == "" {
		return errors.New("give the restored copy's address with -url")
	}
	if url == os.Getenv("DATABASE_URL") {
		return errors.New("this must be the restored copy, never the live database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	pool, err := db.Open(ctx, url, 2)
	if err != nil {
		return err
	}
	defer pool.Close()
	var migrations, orders, users int64
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM schema_migrations), (SELECT count(*) FROM orders), (SELECT count(*) FROM users)`).
		Scan(&migrations, &orders, &users); err != nil {
		return fmt.Errorf("the restored copy is not readable: %w", err)
	}
	if migrations == 0 {
		return errors.New("the restored copy has no migrations: the dump is empty or wrong")
	}
	var unbalanced int64
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT txn_id FROM ledger_entries GROUP BY txn_id HAVING sum(amount_paise) <> 0) x`).
		Scan(&unbalanced); err != nil {
		return err
	}
	if unbalanced > 0 {
		return fmt.Errorf("%d ledger transaction(s) do not balance in the restored copy", unbalanced)
	}
	fmt.Printf("Restored copy is good: %d migrations, %d orders, %d users, ledger balanced.\n", migrations, orders, users)
	return nil
}

// pgxPool wraps the database pool so it can be closed with defer.
type pgxPool struct {
	// Pool is the open connection pool.
	Pool *pgxpool.Pool
}

// Close closes the pool.
func (p *pgxPool) Close() { p.Pool.Close() }
