// The colour of a banner, so the screen around it (the home header behind the search bar) can take
// it on. A slide's own "bg" colour wins; otherwise the photo's average colour comes from its
// blurhash (no download needed), and as a last resort from a tiny decode of the photo itself.

import 'dart:async';
import 'dart:math' as math;
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter/painting.dart';

import '../api/api_client.dart';
import '../api/models.dart';
import 'sdui_models.dart';

const String _b83 = '0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz#\$%*+,-.:;=?@[]^_{|}~';

/// blurhashAverage is the average colour a blurhash encodes (its DC term), or null if it is not one.
Color? blurhashAverage(String hash) {
  if (hash.length < 6) {
    return null;
  }
  int v = 0;
  for (int i = 2; i < 6; i++) {
    final int d = _b83.indexOf(hash[i]);
    if (d < 0) {
      return null;
    }
    v = v * 83 + d;
  }
  return Color(0xFF000000 | (v & 0xFFFFFF));
}

final Map<String, Color> _sampled = <String, Color>{};

/// slideColour is the colour of a hero slide: its "bg" hex, else its photo's average colour.
Future<Color?> slideColour(Map<String, dynamic> slide) async {
  final Color? own = parseHex(asString(slide['bg']));
  if (own != null) {
    return own;
  }
  final MediaView? m = MediaView.fromJson(slide['media']);
  if (m == null) {
    return null;
  }
  // The header meets the photo's top edge, so that edge's colour is what it must match; the
  // blurhash (the whole photo's average) is only the fallback when the photo cannot be read.
  final String url = m.url;
  if (url.isNotEmpty) {
    final Color? known = _sampled[url];
    if (known != null) {
      return known;
    }
    final Color? c = await _sample(url);
    if (c != null) {
      _sampled[url] = c;
      return c;
    }
  }
  return blurhashAverage(m.blurhash);
}

/// _sample decodes the photo at 16×16 px and averages its top three rows (the edge that meets
/// the header).
Future<Color?> _sample(String url) async {
  final Completer<ui.Image?> done = Completer<ui.Image?>();
  final ImageStream stream = ResizeImage(NetworkImage(url), width: 16, height: 16).resolve(ImageConfiguration.empty);
  late final ImageStreamListener l;
  l = ImageStreamListener((ImageInfo info, bool _) {
    if (!done.isCompleted) {
      done.complete(info.image);
    }
    stream.removeListener(l);
  }, onError: (Object _, StackTrace? _) {
    if (!done.isCompleted) {
      done.complete(null);
    }
    stream.removeListener(l);
  });
  stream.addListener(l);
  final ui.Image? img = await done.future.timeout(const Duration(seconds: 4), onTimeout: () => null);
  if (img == null) {
    return null;
  }
  final ByteData? data = await img.toByteData();
  if (data == null) {
    return null;
  }
  int r = 0, g = 0, b = 0, n = 0;
  final int edge = math.min(data.lengthInBytes, img.width * 3 * 4);
  for (int i = 0; i + 3 < edge; i += 4) {
    r += data.getUint8(i);
    g += data.getUint8(i + 1);
    b += data.getUint8(i + 2);
    n++;
  }
  return n == 0 ? null : Color.fromARGB(255, r ~/ n, g ~/ n, b ~/ n);
}

/// headerGradientFor turns a banner colour into a header gradient that white text stays readable
/// on (WCAG AA): the colour is deepened until white has at least 4.5:1 contrast on it, and the top of
/// the gradient is a deeper shade of the same hue.
List<Color> headerGradientFor(Color c) {
  final HSLColor h = HSLColor.fromColor(c);
  // Keep some colour even for grey photos.
  HSLColor base = h.withSaturation(h.saturation < 0.25 ? 0.25 : h.saturation.clamp(0.0, 0.85));
  while (base.toColor().computeLuminance() > 0.18 && base.lightness > 0.05) {
    base = base.withLightness(base.lightness - 0.03);
  }
  final HSLColor deep = base.withLightness((base.lightness * 0.62).clamp(0.04, 1.0));
  return <Color>[deep.toColor(), base.toColor()];
}
