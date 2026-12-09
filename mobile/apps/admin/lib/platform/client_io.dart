import 'package:http/http.dart' as http;

/// makeClient returns a plain HTTP client (no browser cookies off the web).
http.Client makeClient() => http.Client();
