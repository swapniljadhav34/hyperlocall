// Static 3D viewer for a product's GLB model (uploaded by hand by the store or admin; kind "model"
// with an image fallback). It is optional and opened only when the person taps "View in 3D", so the
// model file is never downloaded otherwise.
//
// How it works: Google's <model-viewer> web component (bundled as an asset, see assets/3d/NOTICE.txt)
// runs in a WebView. The page is written inline with its base address set to the model's own CDN
// origin, so the model is fetched same-origin (no CORS rules, no local web server, no AR). The
// page may not navigate anywhere. Where 3D cannot run (no WebView, a broken file, a slow phone)
// the product photo is shown instead with a calm line — never a blank box.

import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:fluentui_system_icons/fluentui_system_icons.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:webview_flutter/webview_flutter.dart';

import '../api/models.dart';
import '../i18n/strings.dart';
import '../motion/device_tier.dart';
import '../theme/hl_theme.dart';
import 'buttons.dart';
import 'stage.dart';

/// canShow3d says whether this phone should offer the 3D viewer for [media]: it must be a GLB
/// model with a safe address, and the phone must be high tier (MASTER_PROMPT 6.4: mid and low
/// phones keep to pictures).
bool canShow3d(MediaView? media, DeviceTier tier) => media != null && media.kind == 'model' && tier == DeviceTier.high && safeModelUrl(media.url);

/// safeModelUrl accepts only https addresses of .glb files (plain http only in debug builds, for
/// the local dev server).
bool safeModelUrl(String url) {
  final Uri? u = Uri.tryParse(url);
  if (u == null || u.host.isEmpty || !u.path.toLowerCase().endsWith('.glb')) {
    return false;
  }
  return u.scheme == 'https' || (kDebugMode && u.scheme == 'http');
}

/// View3dButton is the small "View in 3D" pill drawn over a product stage.
class View3dButton extends StatelessWidget {
  /// Creates the button for [model] (a media view of kind "model").
  const View3dButton({super.key, required this.model, required this.title, this.dark = false});

  /// model is the GLB media view (its fallback is the photo shown while loading).
  final MediaView model;

  /// title is the product's name (read aloud and shown on the viewer page).
  final String title;

  /// dark draws it for the dark studio stage.
  final bool dark;

  @override
  Widget build(BuildContext context) {
    return SecondaryButton(
      label: tr('View in 3D'),
      icon: FluentIcons.cube_24_regular,
      compact: true,
      onPressed: () => Navigator.of(context).push(MaterialPageRoute<void>(
        fullscreenDialog: true,
        builder: (BuildContext c) => ModelViewerPage(model: model, title: title, dark: dark),
      )),
    );
  }
}

/// ModelViewerPage shows one GLB model full screen with a close button.
class ModelViewerPage extends StatelessWidget {
  /// Creates the page.
  const ModelViewerPage({super.key, required this.model, required this.title, this.dark = false});

  /// model is the GLB media view.
  final MediaView model;

  /// title is the product's name.
  final String title;

  /// dark uses the dark studio background (electronics, furniture).
  final bool dark;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color bg = dark ? t.colors.surface : t.colors.canvas;
    final Color ink = dark ? t.colors.ink : t.colors.ink;
    return Scaffold(
      backgroundColor: bg,
      appBar: AppBar(
        backgroundColor: bg,
        foregroundColor: ink,
        elevation: 0,
        title: Text(title, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.heading.copyWith(color: ink)),
        leading: IconButton(icon: const Icon(FluentIcons.dismiss_24_regular), tooltip: tr('Close'), onPressed: () => Navigator.of(context).maybePop()),
      ),
      body: SafeArea(
        child: Column(children: <Widget>[
          Expanded(child: ModelView(model: model, background: bg, label: title)),
          Padding(
            padding: EdgeInsets.all(t.space.md),
            child: Text(tr('Drag to turn. Pinch to zoom.'), style: t.type.caption.copyWith(color: ink.withValues(alpha: 0.72))),
          ),
        ]),
      ),
    );
  }
}

/// ModelView draws the GLB model, with the product photo underneath until the model is ready and
/// in its place if the model cannot be shown.
class ModelView extends StatefulWidget {
  /// Creates the view.
  const ModelView({super.key, required this.model, required this.background, this.label = ''});

  /// model is the GLB media view.
  final MediaView model;

  /// background is the page colour behind the model.
  final Color background;

  /// label names the product for screen readers.
  final String label;

  @override
  State<ModelView> createState() => _ModelViewState();
}

/// _ModelState is where the viewer is.
enum _ModelState { loading, ready, failed }

/// _ModelViewState builds the WebView once and listens to the page.
class _ModelViewState extends State<ModelView> {
  /// _state is loading, ready or failed.
  _ModelState _state = _ModelState.loading;

  /// _controller drives the WebView (null where WebViews cannot run, like widget tests).
  WebViewController? _controller;

  /// _pageWritten turns true once our page is in; after that no navigation is allowed.
  bool _pageWritten = false;

  /// _scriptAsset is the bundled `<model-viewer>` script.
  static const String _scriptAsset = 'packages/hl_kit/assets/3d/model-viewer.min.js';

  @override
  void initState() {
    super.initState();
    if (WebViewPlatform.instance == null || !safeModelUrl(widget.model.url)) {
      _state = _ModelState.failed;
      return;
    }
    _start();
  }

  /// _start writes the viewer page into a fresh WebView.
  Future<void> _start() async {
    final WebViewController c = WebViewController()
      ..setJavaScriptMode(JavaScriptMode.unrestricted)
      ..setBackgroundColor(widget.background)
      ..addJavaScriptChannel('HL', onMessageReceived: (JavaScriptMessage m) => _onPage(m.message))
      ..setNavigationDelegate(NavigationDelegate(
        // Only our own inline page; the viewer never opens links or other pages.
        onNavigationRequest: (NavigationRequest r) => _pageWritten ? NavigationDecision.prevent : NavigationDecision.navigate,
        onPageFinished: (_) => _pageWritten = true,
        onWebResourceError: (WebResourceError e) {
          if (e.isForMainFrame ?? false) {
            _onPage('error');
          }
        },
      ));
    try {
      final String script = await rootBundle.loadString(_scriptAsset);
      final Uri model = Uri.parse(widget.model.url);
      final bool reduced = mounted && MediaQuery.of(context).disableAnimations;
      await c.loadHtmlString(viewerHtml(script: script, modelUrl: widget.model.url, poster: widget.model.fallback?.imageUrl, background: widget.background, autoRotate: !reduced),
          baseUrl: '${model.origin}/');
      if (mounted) {
        setState(() => _controller = c);
      }
    } on Object {
      _onPage('error');
    }
  }

  /// _onPage takes a message from the page: "loaded" or "error".
  void _onPage(String message) {
    if (!mounted) {
      return;
    }
    setState(() => _state = message == 'loaded' ? _ModelState.ready : (message == 'error' ? _ModelState.failed : _state));
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final MediaView? photo = widget.model.fallback;
    return Semantics(
      label: tr('3D model of {name}', {'name': widget.label}),
      child: Stack(fit: StackFit.expand, children: <Widget>[
        // The photo stays under the model until it is ready, and replaces it if it fails.
        if (_state != _ModelState.ready) HlImage(media: photo, fit: BoxFit.contain, fallbackIcon: FluentIcons.cube_24_regular),
        if (_controller != null && _state != _ModelState.failed)
          AnimatedOpacity(
            opacity: _state == _ModelState.ready ? 1 : 0,
            duration: t.motion.part,
            child: WebViewWidget(controller: _controller!),
          ),
        if (_state == _ModelState.loading) Align(alignment: Alignment.bottomCenter, child: LinearProgressIndicator(minHeight: 2, color: t.colors.accent)),
        if (_state == _ModelState.failed)
          Align(
            alignment: Alignment.bottomCenter,
            child: Padding(
              padding: EdgeInsets.all(t.space.md),
              child: Text(tr('The 3D view could not open here. This is the product photo.'), textAlign: TextAlign.center, style: t.type.caption),
            ),
          ),
      ]),
    );
  }
}

/// viewerHtml is the inline page: the `<model-viewer>` script and one model, telling the app when
/// it has loaded or failed. Values are JSON-encoded so no address can break out of the page.
@visibleForTesting
String viewerHtml({required String script, required String modelUrl, String? poster, required Color background, bool autoRotate = true}) {
  final String bg = '#${(background.toARGB32() & 0xFFFFFF).toRadixString(16).padLeft(6, '0')}';
  final String safeScript = script.replaceAll('</script', r'<\/script');
  return '''<!DOCTYPE html>
<html><head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, maximum-scale=1, user-scalable=no">
<style>html,body{margin:0;height:100%;background:$bg;overflow:hidden}model-viewer{width:100%;height:100%;--poster-color:transparent}</style>
<script type="module">$safeScript</script>
</head><body>
<model-viewer id="m" camera-controls touch-action="pan-y" interaction-prompt="none" shadow-intensity="1"${autoRotate ? ' auto-rotate' : ''}></model-viewer>
<script>
  const m = document.getElementById('m');
  m.addEventListener('load', () => HL.postMessage('loaded'));
  m.addEventListener('error', () => HL.postMessage('error'));
  ${poster == null ? '' : 'm.poster = ${jsonEncode(poster)};'}
  m.src = ${jsonEncode(modelUrl)};
</script>
</body></html>''';
}
