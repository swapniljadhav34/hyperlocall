// Cuts every mascot pose out of the brand sheets, pixel for pixel: no redrawing, no retouching,
// only trimming, square padding and scaling. Writes <key>.png at 1024 and 512 px into a working
// folder (the caller turns them into WebP), plus contact sheets on white and on brand ink.
//
//   dart run bin/mascot_cut.dart <muscket dir> <work dir>
//
// Sheets 3-6 and 10-13 are 4x3 grids (2720x1530) with a label under each pose and a corner
// mark; 7-9 are single poses (2048x2048). 1.png (a PDP mock) and 2.png (a presentation) are not
// cut: their poses exist in the sheets.
import 'dart:io';
import 'dart:math' as math;

import 'package:image/image.dart' as img;

/// Sheet file -> number of its first pose (sheet order 1..96).
const sheets = {'5': 1, '3': 13, '10': 25, '4': 37, '6': 49, '12': 61, '13': 73, '11': 85};
const singles = {'7': 'scooter_ride', '8': 'waving_hello', '9': 'carrying_box'};

const keys = [
  'login_welcome', 'best_deals', 'offers_coupons', 'cart_checkout', 'payment_successful', 'order_placed', //
  'packing_order', 'order_in_transit', 'live_tracking', 'out_for_delivery', 'order_delivered', 'rate_review',
  'search_browse', 'empty_cart', 'wishlist', 'flash_sale', 'wallet', 'refer_earn',
  'order_cancelled', 'return_refund', 'customer_support', 'out_of_stock', 'no_internet', 'notifications',
  'home_explore', 'browse_categories', 'my_account', 'select_address', 'promo_applied', 'price_drop',
  'delivery_delayed', 'buy_again', 'order_history', 'secure_checkout', 'send_as_gift', 'vip_member',
  'fashion_store', 'electronics_store', 'courier_service', 'food_delivery', 'electrician', 'plumber',
  'grocery_store', 'pharmacy', 'pet_store', 'hardware_store', 'bakery', 'gift_shop',
  'printing_store', 'subscription', 'bulk_order', 'auction', 'exchange_offer', 'replacement',
  'pre_order', 'event_tickets', 'beauty_store', 'home_decor', 'sports_store', 'toy_store',
  'truck_booking', 'laundry', 'salon', 'home_cleaning', 'ac_repair', 'carpenter',
  'stationery', 'dairy', 'auto_service', 'water_can', 'bill_payment', 'community',
  'otp_verification', 'upi_payment', 'payment_failed', 'loading_please_wait', 'no_search_results', 'location_permission',
  'app_update', 'schedule_delivery', 'voice_search', 'scan_barcode', 'maintenance', 'festive_sale',
  'new_order_alert', 'store_open', 'store_closed', 'inventory', 'sales_analytics', 'earnings',
  'rider_on_duty', 'order_accepted', 'reached_store', 'at_doorstep', 'handover', 'kyc_verified',
];

const alphaOn = 16; // a pixel counts as drawn from this alpha up

void main(List<String> args) {
  if (args.length != 2) {
    stderr.writeln('usage: mascot_cut <muscket dir> <work dir>');
    exit(2);
  }
  final src = args[0], out = args[1];
  Directory('$out/1024').createSync(recursive: true);
  Directory('$out/512').createSync(recursive: true);
  final cut = <String, img.Image>{};
  sheets.forEach((file, first) {
    final sheet = img.decodePng(File('$src/$file.png').readAsBytesSync())!;
    _clearCornerMark(sheet);
    final cw = sheet.width ~/ 4, ch = sheet.height ~/ 3;
    for (var row = 0; row < 3; row++) {
      for (var col = 0; col < 4; col++) {
        final n = first + row * 4 + col;
        final cell = img.copyCrop(sheet, x: col * cw, y: row * ch, width: cw, height: ch);
        _dropLabel(cell);
        cut[keys[n - 1]] = _trimSquare(cell, '$file.png #$n');
      }
    }
  });
  singles.forEach((file, key) {
    final im = img.decodePng(File('$src/$file.png').readAsBytesSync())!;
    _clearCornerMark(im);
    cut[key] = _trimSquare(im, '$file.png');
  });
  for (final e in cut.entries) {
    for (final size in [1024, 512]) {
      final s = img.copyResize(e.value, width: size, height: size, interpolation: img.Interpolation.average);
      File('$out/$size/${e.key}.png').writeAsBytesSync(img.encodePng(s, level: 6));
    }
  }
  _contact(cut, '$out/contact_white.png', img.ColorRgb8(255, 255, 255));
  _contact(cut, '$out/contact_ink.png', img.ColorRgb8(0x18, 0x0D, 0x60));
  stdout.writeln('cut ${cut.length} poses');
}

/// The ✦ mark in the bottom-right corner: every small, separate blob there is cleared (flood fill
/// over the corner region; a blob touching the region's top or left edge belongs to a pose and stays).
void _clearCornerMark(img.Image im) {
  final w = im.width, h = im.height;
  final x0 = (w * 0.88).round(), y0 = (h * 0.80).round();
  final rw = w - x0, rh = h - y0;
  final seen = List<bool>.filled(rw * rh, false);
  bool on(int x, int y) => im.getPixel(x0 + x, y0 + y).a >= alphaOn;
  for (var sy = 0; sy < rh; sy++) {
    for (var sx = 0; sx < rw; sx++) {
      if (seen[sy * rw + sx] || !on(sx, sy)) continue;
      final blob = <int>[];
      final stack = [sy * rw + sx];
      seen[sy * rw + sx] = true;
      var edge = false;
      var minX = rw, minY = rh, maxX = 0, maxY = 0;
      while (stack.isNotEmpty) {
        final i = stack.removeLast();
        blob.add(i);
        final x = i % rw, y = i ~/ rw;
        if (x == 0 || y == 0) edge = true;
        minX = math.min(minX, x);
        maxX = math.max(maxX, x);
        minY = math.min(minY, y);
        maxY = math.max(maxY, y);
        for (final d in const [[1, 0], [-1, 0], [0, 1], [0, -1], [1, 1], [-1, -1], [1, -1], [-1, 1]]) {
          final nx = x + d[0], ny = y + d[1];
          if (nx < 0 || ny < 0 || nx >= rw || ny >= rh) continue;
          final j = ny * rw + nx;
          if (!seen[j] && on(nx, ny)) {
            seen[j] = true;
            stack.add(j);
          }
        }
      }
      final small = maxX - minX < 90 && maxY - minY < 90;
      if (small && !edge) {
        // Clear the blob and its soft edge (alpha below the threshold around it).
        for (var y = math.max(0, minY - 4); y <= math.min(rh - 1, maxY + 4); y++) {
          for (var x = math.max(0, minX - 4); x <= math.min(rw - 1, maxX + 4); x++) {
            im.setPixelRgba(x0 + x, y0 + y, 0, 0, 0, 0);
          }
        }
      }
    }
  }
}

/// Clears the label under a pose: the last band of drawn rows when it is short and low in the cell.
void _dropLabel(img.Image cell) {
  final rows = List<bool>.generate(cell.height, (y) {
    for (var x = 0; x < cell.width; x++) {
      if (cell.getPixel(x, y).a >= alphaOn) return true;
    }
    return false;
  });
  final bands = <List<int>>[];
  int? start;
  var gap = 0;
  for (var y = 0; y <= cell.height; y++) {
    final on = y < cell.height && rows[y];
    if (on) {
      start ??= y;
      gap = 0;
    } else if (start != null) {
      gap++;
      if (gap >= 4 || y == cell.height) {
        bands.add([start, y - gap]);
        start = null;
        gap = 0;
      }
    }
  }
  if (bands.length < 2) {
    throw StateError('no label band found');
  }
  final last = bands.last;
  final height = last[1] - last[0] + 1;
  if (height > cell.height * 0.14 || last[0] < cell.height * 0.70) {
    throw StateError('label band looks wrong: rows ${last[0]}-${last[1]}');
  }
  for (var y = last[0]; y < cell.height; y++) {
    for (var x = 0; x < cell.width; x++) {
      cell.setPixelRgba(x, y, 0, 0, 0, 0);
    }
  }
  // The label of the cell above can spill a few rows into this cell's top edge.
  final first = bands.first;
  if (first[0] <= 2 && first[1] - first[0] < 30) {
    for (var y = 0; y <= first[1] + 2; y++) {
      for (var x = 0; x < cell.width; x++) {
        cell.setPixelRgba(x, y, 0, 0, 0, 0);
      }
    }
  }
}

/// Clears faint stray pixels: anything more than 4 px away from a clearly drawn pixel (the soft
/// edges of the figure itself stay).
void _clearStray(img.Image im) {
  final w = im.width, h = im.height, r = 4;
  final on = List<bool>.generate(w * h, (i) => im.getPixel(i % w, i ~/ w).a >= alphaOn);
  final rowDil = List<bool>.filled(w * h, false);
  for (var y = 0; y < h; y++) {
    var last = -1000;
    for (var x = 0; x < w; x++) {
      if (on[y * w + x]) last = x;
      if (x - last <= r) rowDil[y * w + x] = true;
    }
    last = 100000;
    for (var x = w - 1; x >= 0; x--) {
      if (on[y * w + x]) last = x;
      if (last - x <= r) rowDil[y * w + x] = true;
    }
  }
  for (var x = 0; x < w; x++) {
    var last = -1000;
    final keep = List<bool>.filled(h, false);
    for (var y = 0; y < h; y++) {
      if (rowDil[y * w + x]) last = y;
      if (y - last <= r) keep[y] = true;
    }
    last = 100000;
    for (var y = h - 1; y >= 0; y--) {
      if (rowDil[y * w + x]) last = y;
      if (last - y <= r) keep[y] = true;
    }
    for (var y = 0; y < h; y++) {
      if (!keep[y] && im.getPixel(x, y).a > 0) im.setPixelRgba(x, y, 0, 0, 0, 0);
    }
  }
}

/// Trims to the drawn pixels and pads to a square with a small margin (transparent).
img.Image _trimSquare(img.Image im, String name) {
  _clearStray(im);
  var minX = im.width, minY = im.height, maxX = -1, maxY = -1;
  for (var y = 0; y < im.height; y++) {
    for (var x = 0; x < im.width; x++) {
      if (im.getPixel(x, y).a > 0) {
        minX = math.min(minX, x);
        minY = math.min(minY, y);
        maxX = math.max(maxX, x);
        maxY = math.max(maxY, y);
      }
    }
  }
  if (maxX < 0) throw StateError('$name is empty');
  final w = maxX - minX + 1, h = maxY - minY + 1;
  final side = (math.max(w, h) * 1.04).ceil();
  final sq = img.Image(width: side, height: side, numChannels: 4);
  // Bottom-aligned (feet on the same line in every pose), centred across.
  final dx = (side - w) ~/ 2, dy = side - h - ((side - math.max(w, h)) ~/ 2);
  img.compositeImage(sq, img.copyCrop(im, x: minX, y: minY, width: w, height: h), dstX: dx, dstY: dy, blend: img.BlendMode.direct);
  return sq;
}

void _contact(Map<String, img.Image> cut, String path, img.Color bg) {
  const cell = 160, cols = 11;
  final rows = (cut.length / cols).ceil();
  final sheet = img.Image(width: cols * cell, height: rows * cell);
  img.fill(sheet, color: bg);
  var i = 0;
  for (final e in cut.values) {
    final s = img.copyResize(e, width: cell - 8, height: cell - 8, interpolation: img.Interpolation.average);
    img.compositeImage(sheet, s, dstX: (i % cols) * cell + 4, dstY: (i ~/ cols) * cell + 4);
    i++;
  }
  File(path).writeAsBytesSync(img.encodePng(sheet));
}
