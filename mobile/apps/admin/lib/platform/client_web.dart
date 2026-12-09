import 'package:http/browser_client.dart';
import 'package:http/http.dart' as http;

/// makeClient returns a browser client that sends the console's refresh cookie to the API (the
/// cookie is HttpOnly and SameSite=Strict, limited to /v1/auth/).
http.Client makeClient() => BrowserClient()..withCredentials = true;
