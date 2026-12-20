// Paying with a UPI app and reading its answer. On Android the link opens through the app's "hl/upi"
// channel (MainActivity) for a result, so the UPI app's own answer comes back by itself: success or
// failure, its transaction id, our reference and the bank's UTR. Nobody types a 12-digit number.
// Elsewhere (iPhone, web) the link just opens and the answer is "no_result": the shop then checks
// its bank. The server records the answer as a claim; only the shop's check marks the order paid.

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:hl_kit/hl_kit.dart';

/// UpiAppResult is what the UPI app answered.
class UpiAppResult {
  /// Creates the answer.
  const UpiAppResult({required this.status, this.txnId = '', this.txnRef = '', this.utr = ''});

  /// fromMap reads the channel's answer.
  factory UpiAppResult.fromMap(Map<Object?, Object?>? m) {
    final Map<String, dynamic> v = asMap(m);
    final String s = asString(v['status']);
    return UpiAppResult(
      status: const <String>{'success', 'failure', 'submitted', 'no_result'}.contains(s) ? s : 'no_result',
      txnId: asString(v['txn_id']),
      txnRef: asString(v['txn_ref']),
      utr: asString(v['utr']),
    );
  }

  /// status is "success", "failure", "submitted" (the bank is still working on it) or "no_result".
  final String status;

  /// txnId is the UPI app's transaction id.
  final String txnId;

  /// txnRef is our reference as the app echoed it back.
  final String txnRef;

  /// utr is the bank's 12-digit reference (when the app gave one).
  final String utr;

  /// body is what the server's /pay/upi-result wants.
  Map<String, dynamic> get body => <String, dynamic>{'status': status, 'txn_id': txnId, 'txn_ref': txnRef, 'utr': utr};

  /// reference is the number shown to the customer (the bank's UTR, else the app's id).
  String get reference => utr.isNotEmpty ? utr : txnId;
}

/// _channel is MainActivity's UPI channel.
const MethodChannel _channel = MethodChannel('hl/upi');

/// payByUpiApp opens [link] in a UPI app and returns its answer, or null when no UPI app is on the
/// phone.
Future<UpiAppResult?> payByUpiApp(String link) async {
  if (!kIsWeb && defaultTargetPlatform == TargetPlatform.android) {
    try {
      final Map<Object?, Object?>? out = await _channel.invokeMethod<Map<Object?, Object?>>('pay', <String, dynamic>{'link': link});
      return UpiAppResult.fromMap(out);
    } on PlatformException catch (e) {
      if (e.code == 'no_app') {
        return null;
      }
      // Any other problem: open the link the plain way below.
    } on MissingPluginException {
      // An older build without the channel: open the link the plain way below.
    }
  }
  final bool opened = await openExternal(link);
  return opened ? const UpiAppResult(status: 'no_result') : null;
}
