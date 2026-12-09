# hl_admin — HyperLocall admin console (Flutter Web)

Master Service Switchboard and operations (partners, pilots, maintenance mode, CA exports).

- Run locally: `flutter run -d chrome --web-port 5175 --dart-define=HL_API=http://localhost:8080`
  (port 5175 is the dev default of `WEB_APP_ORIGINS` admin=... and `ALLOWED_ORIGINS` on the server).
- Release build: `flutter build web --release --dart-define=HL_API=https://api.<your-domain>`
  (release builds refuse a plain-http API).
- Sign-in keeps the access token in memory only; the refresh token is the server's HttpOnly
  cookie, so a page reload signs back in without storing a secret in the page.
- Tests: `flutter test` (fake API; covers sign-in set-up, switchboard blockers and role gates,
  testers, partners, pilots, maintenance, exports, layout at 1280/1024 wide).
