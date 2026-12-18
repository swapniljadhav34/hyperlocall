// Preview helpers for Flutter Widget Previewer (`@Preview`) across HyperLocall packages and apps.

import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/widget_previews.dart';
import 'package:http/http.dart' as http;

import '../api/api_client.dart';
import '../api/token_store.dart';
import '../app/services.dart';
import '../core/cache.dart';
import '../core/config.dart';
import '../motion/device_tier.dart';
import '../theme/hl_theme.dart';
import '../theme/tokens.dart';

/// PreviewHttpClient returns in-memory JSON immediately so previews never wait on a network server.
class PreviewHttpClient extends http.BaseClient {
  /// Creates an offline preview client with optional mocked [routes] keyed by URL path.
  PreviewHttpClient([this.routes = const <String, Object?>{}]);

  /// routes maps request paths (such as `/v1/partner/stock`) to JSON-encodable response bodies.
  final Map<String, Object?> routes;

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async {
    final Object body = routes[request.url.path] ?? const <String, dynamic>{};
    final List<int> bytes = utf8.encode(jsonEncode(body));
    return http.StreamedResponse(
      Stream<List<int>>.value(bytes),
      200,
      headers: const <String, String>{'content-type': 'application/json'},
    );
  }
}

/// previewServices builds an in-memory, offline [HlServices] instance safe for widget previews.
HlServices previewServices(
  HlApp app, {
  bool signedIn = true,
  String role = 'customer',
  Map<String, Object?> routes = const <String, Object?>{},
}) {
  final HlConfig config = HlConfig(app: app, apiBase: 'https://preview.local', appVersion: '0.1.0');
  final MemorySecretBox box = MemorySecretBox();
  final TokenStore tokens = TokenStore(app: app.name, box: box);
  if (signedIn) {
    tokens.accessToken = 'preview-access-token';
    tokens.principal = <String, dynamic>{'id': 'preview-user', 'role': role, 'store_id': 'store-1'};
  }
  final HlApi api = HlApi(config: config, tokens: tokens, httpClient: PreviewHttpClient(routes));
  return HlServices(
    config: config,
    tokens: tokens,
    api: api,
    cache: MemoryCache(),
    tier: DeviceTier.high,
    liveUpdates: false,
  );
}

/// HlPreviewThemeData injects HyperLocall's [ThemeData] and [HlTheme] matching preview brightness.
final class HlPreviewThemeData extends PreviewThemeData {
  /// Creates the HyperLocall preview theme.
  const HlPreviewThemeData();

  @override
  Widget apply(BuildContext context, Widget child) {
    final bool isNight = MediaQuery.maybePlatformBrightnessOf(context) == Brightness.dark;
    final HlThemeData hl = HlThemeData(
      tokens: builtInTokens,
      isNight: isNight,
      tier: DeviceTier.high,
      reduceMotion: false,
    );
    return Theme(
      data: hl.material(),
      child: HlTheme(
        data: hl,
        child: DefaultTextStyle.merge(
          style: hl.type.body,
          child: child,
        ),
      ),
    );
  }
}

/// hlPreviewTheme returns HyperLocall's [PreviewThemeData] for `@Preview` annotations.
PreviewThemeData hlPreviewTheme() => const HlPreviewThemeData();

/// HlWidgetPreview configures a preview for standalone kit widgets with HyperLocall theming.
final class HlWidgetPreview extends Preview {
  /// Creates a widget preview annotation.
  const HlWidgetPreview({
    super.name,
    super.group,
    super.size,
    super.brightness,
    super.textScaleFactor,
    super.wrapper,
    super.localizations,
  }) : super(theme: hlPreviewTheme);
}

/// HlPhonePreview configures a phone-sized (390×844) screen preview with HyperLocall theming.
final class HlPhonePreview extends Preview {
  /// Creates a phone-sized screen preview annotation.
  const HlPhonePreview({
    super.name,
    super.group,
    super.size = const Size(390, 844),
    super.brightness,
    super.textScaleFactor,
    super.wrapper,
    super.localizations,
  }) : super(theme: hlPreviewTheme);
}

/// HlWebPreview configures a desktop-sized (1120×740) screen preview with HyperLocall theming.
final class HlWebPreview extends Preview {
  /// Creates a desktop web screen preview annotation.
  const HlWebPreview({
    super.name,
    super.group,
    super.size = const Size(1120, 740),
    super.brightness,
    super.textScaleFactor,
    super.wrapper,
    super.localizations,
  }) : super(theme: hlPreviewTheme);
}
