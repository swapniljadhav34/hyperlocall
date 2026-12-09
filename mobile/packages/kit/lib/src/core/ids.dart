// Random ids made on the phone: Idempotency-Key headers and client order ids.
// They come from the operating system's secure random source, so they cannot be guessed.

import 'dart:math';

/// _secure is the cryptographically secure random source shared by every id.
final Random _secure = Random.secure();

/// newId returns a random version-4 UUID like "3f2b8c1e-9a4d-4f6b-8c2e-1d7a9b3c5e6f".
/// Used for the Idempotency-Key header and for client_order_id, so sending a request twice
/// never makes two orders or two payments.
String newId() {
  // bytes are 16 random bytes.
  final List<int> bytes = List<int>.generate(16, (_) => _secure.nextInt(256));
  // Set the version (4) and variant (10xx) bits as RFC 4122 asks.
  bytes[6] = (bytes[6] & 0x0f) | 0x40;
  bytes[8] = (bytes[8] & 0x3f) | 0x80;
  // hex is the bytes as lowercase hexadecimal text.
  final String hex = bytes.map((int b) => b.toRadixString(16).padLeft(2, '0')).join();
  return '${hex.substring(0, 8)}-${hex.substring(8, 12)}-${hex.substring(12, 16)}-'
      '${hex.substring(16, 20)}-${hex.substring(20)}';
}
