// Package vault keeps identity and health documents (KYC papers, licences, pilot documents, later
// prescriptions) apart from everything else (MASTER_PROMPT 1.5):
//   - each file is sealed with SENSITIVE_ENCRYPTION_KEY, bound to its own row id, so a sealed file
//     copied onto another row cannot be opened;
//   - files live in the database schema "sensitive", which can be granted separately;
//   - every read is written to sensitive.access_log (who, why, from where) and cannot be erased.
package vault

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/secretbox"
	"hyperlocall/internal/upload"
)

// Vault stores and opens sensitive documents.
type Vault struct {
	// Box is the sensitive-data box (a different key from the settings box).
	Box *secretbox.Box
}

// bindTo is the text a document's sealed bytes are bound to.
func bindTo(id string) string { return "document:" + id }

// Doc describes a stored document (without its content).
type Doc struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	ContentType string `json:"content_type"`
	SizeBytes   int    `json:"size_bytes"`
}

// Put seals and stores a checked file for an owner. ownerType is partner, pilot or customer.
func (v *Vault) Put(ctx context.Context, q db.Querier, ownerType, ownerID, kind string, f upload.File, uploadedBy string) (Doc, error) {
	if v.Box == nil {
		return Doc{}, errors.New("the sensitive-data key is not set")
	}
	sum := sha256.Sum256(f.Bytes)
	// The id is chosen first so the sealed bytes can be bound to it.
	var id string
	if err := q.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&id); err != nil {
		return Doc{}, err
	}
	sealed, err := v.Box.SealBytes(f.Bytes, bindTo(id))
	if err != nil {
		return Doc{}, err
	}
	if _, err := q.Exec(ctx, `INSERT INTO sensitive.documents (id, owner_type, owner_id, kind, content_type, size_bytes, sha256, sealed, uploaded_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		id, ownerType, ownerID, kind, f.ContentType, len(f.Bytes), hex.EncodeToString(sum[:]), sealed, uploadedBy); err != nil {
		return Doc{}, err
	}
	return Doc{ID: id, Kind: kind, ContentType: f.ContentType, SizeBytes: len(f.Bytes)}, nil
}

// Reader is who is opening a document and why (written to the access log).
type Reader struct {
	ActorType, ActorID, Reason, IP string
}

// Open returns a document's content after recording the read. ownerType and ownerID must match the
// document, so a caller can only open documents of the record it is looking at.
func (v *Vault) Open(ctx context.Context, q db.Querier, id, ownerType, ownerID string, who Reader) ([]byte, string, error) {
	var sealed []byte
	var contentType string
	err := q.QueryRow(ctx, `SELECT sealed, content_type FROM sensitive.documents
		WHERE id::text = $1 AND owner_type = $2 AND owner_id::text = $3 AND deleted_at IS NULL`, id, ownerType, ownerID).Scan(&sealed, &contentType)
	if db.IsNoRows(err) {
		return nil, "", httpx.NotFound("Document not found.")
	}
	if err != nil {
		return nil, "", err
	}
	if _, err := q.Exec(ctx, `INSERT INTO sensitive.access_log (document_id, actor_type, actor_id, reason, ip) VALUES ($1, $2, $3, $4, $5)`,
		id, who.ActorType, who.ActorID, who.Reason, who.IP); err != nil {
		return nil, "", err
	}
	plain, err := v.Box.OpenBytes(sealed, bindTo(id))
	if err != nil {
		return nil, "", err
	}
	return plain, contentType, nil
}

// Owned reports whether a document belongs to an owner (used before linking it to a licence).
func Owned(ctx context.Context, q db.Querier, id, ownerType, ownerID string) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sensitive.documents
		WHERE id::text = $1 AND owner_type = $2 AND owner_id::text = $3 AND deleted_at IS NULL)`, id, ownerType, ownerID).Scan(&ok)
	return ok, err
}
