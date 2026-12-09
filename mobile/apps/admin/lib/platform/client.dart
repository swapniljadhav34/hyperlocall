// Picks the HTTP client for the platform: in the browser it sends the HttpOnly refresh cookie
// (withCredentials); elsewhere (tests, desktop debugging) a plain client.
export 'client_io.dart' if (dart.library.js_interop) 'client_web.dart';
