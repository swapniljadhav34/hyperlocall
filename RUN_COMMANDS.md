# HyperLocall: run commands (PowerShell, Windows)

Local demo stack only. It uses the throwaway database `hldemo`, never the dev or live database.
Each numbered block is its own PowerShell window. `ZA222V6N8T` is the Motorola test phone: run
`adb devices` to see the current id.

Not every command here has been run end to end. If one fails, check the error first.

## 0. One-time setup

```powershell
cd C:\Users\swapn\HyperLocall\mobile
flutter pub get
docker update --restart unless-stopped hl-test-pg hl-test-valkey
```

## 1. Database and cache

Docker Desktop stops these containers whenever it restarts (exit code 255, "connection refused" on
port 55432). Start them again:

```powershell
docker start hl-test-pg hl-test-valkey
```

- Postgres: port 55432, user `postgres`, password `test`, database `hldemo`
- Valkey: port 56379
- Do not start `hm-test-pg` at the same time: it also uses port 55432.
- If `hldemo` is missing: `docker exec hl-test-pg psql -U postgres -c "CREATE DATABASE hldemo;"`

## 2. Backend API (window 1, leave running)

```powershell
cd C:\Users\swapn\HyperLocall\server
$env:DATABASE_URL = "postgres://postgres:test@localhost:55432/hldemo?sslmode=disable"
$env:REDIS_URL    = "redis://localhost:56379"
$env:HTTP_ADDR    = ":8080"
go run ./cmd/api
```

PowerShell uses `$env:NAME = "value"`, not `export`. Variables last only for that window. The API
migrates the database on start and also runs the background jobs (unless `RUN_WORKERS=false`).

## 3. Seed data (window 2, first time only)

```powershell
cd C:\Users\swapn\HyperLocall\server
$env:DATABASE_URL = "postgres://postgres:test@localhost:55432/hldemo?sslmode=disable"
go run ./cmd/seed        # default Studio pages
go run ./cmd/seeddemo    # demo stores, products, a rider and an admin
```

`seeddemo` may also need `$env:MEDIA_DIR` set to the same folder as the API.

## 4. Admin console in Chrome (includes the Studio screens)

```powershell
cd C:\Users\swapn\HyperLocall\mobile\apps\admin
flutter run -d chrome --web-port 5173 --dart-define=HL_API=http://localhost:8080
```

On the web the default API address is already `http://localhost:8080`, so `--dart-define` is optional.

**Always pass `--web-port`.** The API only accepts browser calls from `http://localhost:5173` to
`5177` (`ALLOWED_ORIGINS`, `server/internal/config`). Without a fixed port Chrome gets a random one,
and the API log shows `OPTIONS /v1/admin/auth/login 404`. Use `5173` for admin and `5174` for a
second web app. To allow other origins, set `$env:ALLOWED_ORIGINS` (comma-separated) before
`go run ./cmd/api`.

## 5. Studio phone app (`mobile\apps\studio`, Android only)

```powershell
adb reverse tcp:8080 tcp:8080
cd C:\Users\swapn\HyperLocall\mobile\apps\studio
flutter run -d ZA222V6N8T --dart-define=HL_API=http://localhost:8080
```

## 6. Customer, partner and pilot apps on the phone

```powershell
adb reverse tcp:8080 tcp:8080
cd C:\Users\swapn\HyperLocall\mobile\apps\customer
flutter run -d ZA222V6N8T --dart-define=HL_API=http://localhost:8080
```

Use `partner` or `pilot` instead of `customer` for those apps.

- The default API address in these apps is `http://10.0.2.2:8080`, which only works in the Android
  emulator. On a real phone pass `HL_API` and run `adb reverse`.
- Run `adb reverse` again every time the phone is unplugged and replugged.
- Emulator instead of phone: `flutter emulators --launch <id>`, then `flutter run` with no
  `--dart-define`.

## Handy commands

In the `flutter run` window: `r` hot reload, `R` hot restart, `q` quit.

```powershell
adb devices                          # phones and emulators
adb reverse --list                   # active port forwards
adb logcat | Select-String flutter   # app logs
adb install -r path\to\app.apk       # install or update an APK
adb shell pm clear <package.id>      # wipe an app's data (fresh sign-in)
adb kill-server; adb start-server    # fix "offline" or "unauthorized"
```

## Notes

- adb is installed with the Android SDK at `C:\Users\swapn\AppData\Local\Android\Sdk\platform-tools`
  (on PATH). On another PC: Android Studio, SDK Manager, SDK Tools, "Android SDK Platform-Tools".
- Admin and Studio sign-in needs a two-step admin login. Publishing a Studio page needs a second
  admin to approve it (the two-admin rule in `STATUS.md`). `seeddemo` adds an admin, or set
  `ADMIN_BOOTSTRAP_EMAIL` and `ADMIN_BOOTSTRAP_PASSWORD` before the first API start.
- `cmd/worker` and `cmd/sentinel` are separate programs and are not needed for local work.
- Other programs in `server\cmd`: `admintool`, `contracts` (`go run ./cmd/contracts` regenerates the
  API contracts), `seedimages`.
- Regenerate the animated mascot images:
  `python mobile\tools\mascot_cut\intent_cut.py "muscket\animated muscket" mobile\packages\kit\assets\mascot\intents`
  (needs `pip install pillow numpy scipy`).
