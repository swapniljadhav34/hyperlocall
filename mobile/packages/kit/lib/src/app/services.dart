// HlServices wires the pieces every app needs once at start-up: configuration, tokens, API client,
// live stream, cache, theme engine, start-call repository and device tier. It also signs in with the
// phone OTP and signs out (shared by all three apps).

import 'dart:async';

import 'package:flutter/foundation.dart';

import '../api/api_client.dart';
import '../api/experience_repo.dart';
import '../api/live_stream.dart';
import '../api/token_store.dart';
import '../core/app_check.dart';
import '../core/cache.dart';
import '../core/camera.dart';
import '../core/config.dart';
import '../core/push.dart';
import '../i18n/kit_texts.dart';
import '../i18n/strings.dart';
import '../maps/map_style.dart';
import '../mascot/mascot_library.dart';
import '../mascot/mascot_view.dart';
import '../motion/device_tier.dart';
import '../theme/theme_engine.dart';

/// HlServices holds the app's long-lived helpers.
class HlServices extends ChangeNotifier {
  /// Creates services from parts (tests pass fakes, and [liveUpdates] false keeps the socket shut).
  HlServices(
      {required this.config,
      required this.tokens,
      required this.api,
      required this.cache,
      required this.tier,
      PhotoTaker? camera,
      AppCheck? appCheck,
      HlPush? push,
      bool liveUpdates = true})
      : camera = camera ?? CameraPhotoTaker(),
        appCheck = appCheck ?? const AppCheck(),
        push = push ?? HlPush(api: api),
        stream = LiveStream(api, enabled: liveUpdates),
        theme = ThemeEngine(cache: cache),
        experience = ExperienceRepo(api: api, cache: cache),
        mapStyle = MapStyleRepo(api: api, cache: cache),
        strings = HlStrings(cache: cache) {
    strings.register(kitTexts);
    HlStrings.current = strings;
    api.onSignedOut = () {
      notifyListeners();
    };
  }

  /// start builds the real services for [app] (secure storage, preferences, device tier).
  static Future<HlServices> start(HlApp app, {String appVersion = '0.1.0'}) async {
    final HlConfig config = HlConfig.fromEnvironment(app: app, appVersion: appVersion);
    final TokenStore tokens = TokenStore(app: app.name);
    await tokens.load();
    final HlApi api = HlApi(config: config, tokens: tokens);
    final HlServices s = HlServices(config: config, tokens: tokens, api: api, cache: PrefsCache(), tier: await detectDeviceTier());
    await s.theme.loadCached();
    // The mascot: the recolour shader and any poses an admin replaced (never blocks start-up).
    unawaited(MascotTint.load());
    unawaited(MascotLibrary.instance.load(api, s.cache));
    if (app == HlApp.customer) {
      // Only the customer app speaks Hindi and Marathi so far; partner and pilot stay English.
      await s.strings.loadSaved();
    }
    if (s.signedIn) {
      // Fire-and-forget: a cold start with a stored session re-registers this phone's push token
      // without holding up the first frame (Firebase set-up can be slow, or absent entirely).
      unawaited(s.push.start());
    }
    return s;
  }

  /// config is the server address and app name.
  final HlConfig config;

  /// tokens holds the sign-in.
  final TokenStore tokens;

  /// api calls the server.
  final HlApi api;

  /// cache keeps start-up data.
  final KeyValueCache cache;

  /// tier is the phone's device tier.
  final DeviceTier tier;

  /// camera takes proof photos (a fake in tests).
  final PhotoTaker camera;

  /// appCheck makes the Play Integrity statement sent with a code request (a fake in tests).
  final AppCheck appCheck;

  /// push registers this phone for Firebase push and handles incoming notifications.
  final HlPush push;

  /// stream is the live updates socket.
  final LiveStream stream;

  /// theme is the theme engine.
  final ThemeEngine theme;

  /// experience loads the start call.
  final ExperienceRepo experience;

  /// mapStyle gives the MapLibre style for our PMTiles map (null = map not set up).
  final MapStyleRepo mapStyle;

  /// strings is the chosen language and its lines (tr() reads it).
  final HlStrings strings;

  /// signedIn is true when a sign-in is stored.
  bool get signedIn => tokens.isSignedIn;

  /// sendOtp asks the server to send a code to [phone]. The code goes by Telegram (the person shares
  /// their number with the HyperLocall bot once; the answer always carries the bot link), or by
  /// WhatsApp when the owner switched it on. [channel] asks for one way ("telegram" or "whatsapp").
  /// On Android the request carries a Play Integrity statement bound to a one-time number.
  Future<OtpSent> sendOtp(String phone, {String? channel}) async {
    final Map<String, dynamic> body = <String, dynamic>{'phone': phone, 'app': config.app.name, 'platform': appCheck.platform};
    if (channel != null) {
      body['channel'] = channel;
    }
    if (appCheck.platform == 'android') {
      try {
        final Map<String, dynamic> n = await api.post('/v1/auth/otp/nonce', signedIn: false);
        final String nonce = asString(n['nonce']);
        final String? token = asString(n['mode']) == 'off' ? null : await appCheck.token(nonce);
        if (token != null) {
          body['nonce'] = nonce;
          body['integrity_token'] = token;
        }
      } on ApiError {
        // Without the statement the server's own setting decides (and says why if it refuses).
      }
    }
    final Map<String, dynamic> out = await api.post('/v1/auth/otp/send', body: body, signedIn: false);
    final String via = asString(out['channel']);
    return OtpSent(
      codeLength: asInt(out['code_length'], 6),
      channel: const <String>{'telegram', 'whatsapp', 'sms'}.contains(via) ? via : 'telegram',
      telegramLink: asString(out['telegram_link']),
    );
  }

  /// verifyOtp checks the code and signs in. Returns true for a brand-new account.
  Future<bool> verifyOtp(String phone, String code) async {
    final Map<String, dynamic> out = await api.post('/v1/auth/otp/verify',
        body: <String, dynamic>{'phone': phone, 'app': config.app.name, 'code': code, 'platform': defaultTargetPlatform.name},
        signedIn: false);
    await tokens.savePair(asMap(out['tokens']));
    notifyListeners();
    unawaited(push.start());
    return asBool(out['new_account']);
  }

  /// ensureAccess makes sure there is a fresh access token (after a cold start only the refresh
  /// token is stored).
  Future<void> ensureAccess() async {
    if (tokens.accessToken == null && tokens.hasRefresh) {
      await api.refresh();
    }
  }

  /// signOut ends the session on the server (best effort) and forgets it here.
  Future<void> signOut() async {
    await push.stop();
    try {
      final String? refresh = await tokens.readRefresh();
      if (refresh != null) {
        await api.post('/v1/auth/logout', body: <String, dynamic>{'refresh_token': refresh}, signedIn: false);
      }
    } on ApiError {
      // offline: the session ends on the server when it expires
    }
    await stream.close();
    await tokens.clear();
    notifyListeners();
  }
}

/// OtpSent says how a login code went out.
class OtpSent {
  /// Creates the answer.
  const OtpSent({required this.codeLength, required this.channel, this.telegramLink = ''});

  /// codeLength is how many digits the code has.
  final int codeLength;

  /// channel is "telegram", "whatsapp" or "sms".
  final String channel;

  /// telegramLink opens the HyperLocall bot for this number ("" when Telegram is off). A number not
  /// connected yet gets its code after tapping "Share my number" there.
  final String telegramLink;
}

/// telegramLinkOf returns the bot link of a "connect Telegram first" answer (code
/// telegram_link_required), or "" for any other error. Screens that ask for a code (changing a UPI
/// ID, an owner's consent, deleting an account) open it so the code can arrive.
String telegramLinkOf(ApiError e) => e.code == 'telegram_link_required' ? asString(e.details['link']) : '';
