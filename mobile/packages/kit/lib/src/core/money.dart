// Money display. Money is always whole paise (an int); this file only turns paise into text.
// It never does arithmetic that decides a price: the server prices everything (CLAUDE.md section 4).

/// formatRupees turns paise into Indian rupee text with Indian digit grouping:
/// 12345600 paise → "₹1,23,456". Paise are shown only when they are not zero: 54050 → "₹540.50".
String formatRupees(int paise, {bool showPlus = false}) {
  // negative remembers the sign, because grouping works on the absolute value.
  final bool negative = paise < 0;
  // absolutePaise is the amount without its sign.
  final int absolutePaise = paise.abs();
  // rupees is the whole-rupee part; remainder is the paise part (0–99).
  final int rupees = absolutePaise ~/ 100;
  final int remainder = absolutePaise % 100;
  // grouped is the rupee part with Indian commas.
  final String grouped = groupIndian(rupees);
  // decimals is ".50" when there are paise, else nothing.
  final String decimals = remainder == 0 ? '' : '.${remainder.toString().padLeft(2, '0')}';
  // sign is "−" for negatives, "+" when asked for, else nothing.
  final String sign = negative ? '−' : (showPlus && paise > 0 ? '+' : '');
  return '$sign₹$grouped$decimals';
}

/// groupIndian writes a whole number with Indian grouping: the last three digits, then pairs.
/// 1234567 → "12,34,567".
String groupIndian(int value) {
  // digits is the number as plain text.
  final String digits = value.abs().toString();
  if (digits.length <= 3) {
    return value < 0 ? '-$digits' : digits;
  }
  // lastThree are the final three digits; head is everything before them.
  final String lastThree = digits.substring(digits.length - 3);
  String head = digits.substring(0, digits.length - 3);
  // parts collects the head in pairs from the right.
  final List<String> parts = <String>[];
  while (head.length > 2) {
    parts.insert(0, head.substring(head.length - 2));
    head = head.substring(0, head.length - 2);
  }
  if (head.isNotEmpty) {
    parts.insert(0, head);
  }
  final String out = '${parts.join(',')},$lastThree';
  return value < 0 ? '-$out' : out;
}

/// formatBasisPoints turns basis points into a percent label: 1250 → "12.5%", 500 → "5%".
String formatBasisPoints(int basisPoints) {
  // whole is the percent before the decimal point; part is the hundredths.
  final int whole = basisPoints ~/ 100;
  final int part = (basisPoints % 100).abs();
  if (part == 0) {
    return '$whole%';
  }
  // trimmed drops a trailing zero: 50 → "5".
  final String trimmed = part % 10 == 0 ? '${part ~/ 10}' : part.toString().padLeft(2, '0');
  return '$whole.$trimmed%';
}

/// formatDistance turns metres into a short label: 850 → "850 m", 2300 → "2.3 km".
String formatDistance(int metres) {
  if (metres < 1000) {
    return '$metres m';
  }
  // tenths is the distance in tenths of a kilometre, rounded.
  final int tenths = (metres + 50) ~/ 100;
  return '${tenths ~/ 10}.${tenths % 10} km';
}

/// formatRating turns a rating times 100 into "4.6" (0 means no ratings yet, shown as "New").
String formatRating(int ratingX100) {
  if (ratingX100 <= 0) {
    return 'New';
  }
  // tenths is the rating rounded to one decimal place.
  final int tenths = (ratingX100 + 5) ~/ 10;
  return '${tenths ~/ 10}.${tenths % 10}';
}
