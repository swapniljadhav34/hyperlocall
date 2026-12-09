// App language: English, Hindi and Marathi, written the way people speak (everyday Hinglish /
// Marathi with common English words like "order", "delivery", "payment" — never formal shuddh).
//
// Code keeps the English line readable at the call site: `tr('Good morning')`. Each app bundles
// a table (HlText) that gives every English line a stable key plus its Hindi and Marathi wording.
// The admin can change any line from the console by its key (GET /v1/texts); the phone then uses
// the admin's wording. Lookup order for a line:
//   1. the admin's wording in the chosen language,
//   2. the bundled wording in the chosen language,
//   3. the admin's English wording,
//   4. the bundled English line (the text passed to tr).
// Placeholders are written {name} and filled from the args map.

import 'dart:ui' show Locale, PlatformDispatcher;

import 'package:flutter/widgets.dart';

import '../api/experience_repo.dart';
import '../core/cache.dart';

/// HlLang is a language the apps speak.
enum HlLang {
  /// en is English.
  en('English', Locale('en', 'IN')),

  /// hi is Hindi (spoken Hinglish, Devanagari script).
  hi('हिंदी', Locale('hi', 'IN')),

  /// mr is Marathi (spoken, Devanagari script).
  mr('मराठी', Locale('mr', 'IN'));

  const HlLang(this.nativeName, this.locale);

  /// nativeName is the language's name in itself (shown in the picker).
  final String nativeName;

  /// locale is the Flutter locale (dates, Material buttons).
  final Locale locale;

  /// code is "en", "hi" or "mr" (the server's column names).
  String get code => name;

  /// fromCode reads a code; anything unknown is English.
  static HlLang fromCode(String? code) => HlLang.values.firstWhere((HlLang l) => l.code == code, orElse: () => HlLang.en);
}

/// HlText is one bundled line: its stable [key] (the admin edits by it), the English line, and
/// its spoken Hindi and Marathi wording.
class HlText {
  /// Creates a line. [context] separates two meanings of one English word ("Home" the tab vs
  /// "Home" the address label); such lines are read with trIn().
  const HlText(this.key, this.en, this.hi, this.mr, {this.context = ''});

  /// context names the meaning when one English word has two (empty for most lines).
  final String context;

  /// key is the stable id, like "home.morning" (lowercase, digits, "_" and ".").
  final String key;

  /// en is the English line exactly as written in code.
  final String en;

  /// hi is the Hindi wording.
  final String hi;

  /// mr is the Marathi wording.
  final String mr;

  /// of returns the wording in [lang].
  String of(HlLang lang) => switch (lang) { HlLang.en => en, HlLang.hi => hi, HlLang.mr => mr };
}

/// HlStrings holds the chosen language, the bundled tables and the admin's wording.
class HlStrings extends ChangeNotifier {
  /// Creates the strings. [cache] keeps the chosen language on the phone.
  HlStrings({KeyValueCache? cache}) : _cache = cache; // ignore: prefer_initializing_formals

  /// current is the app-wide instance tr() reads. HlServices sets it at start-up; tests get a
  /// plain English one.
  static HlStrings current = HlStrings();

  /// _cache keeps the chosen language (null in tests).
  final KeyValueCache? _cache;

  /// _byEnglish finds a bundled line by its English text.
  final Map<String, HlText> _byEnglish = <String, HlText>{};

  /// _own is the admin's wording in the chosen language, by key.
  Map<String, String> _own = <String, String>{};

  /// _adminEnglish is the admin's English wording for keys with no line in the chosen language.
  Map<String, String> _adminEnglish = <String, String>{};

  /// _lang is the chosen language.
  HlLang _lang = HlLang.en;

  /// _version is the texts version last loaded (from the start call).
  int _version = 0;

  /// _cacheKey is where the chosen language is kept.
  static const String _cacheKey = 'hl.lang';

  /// lang is the chosen language.
  HlLang get lang => _lang;

  /// register adds a bundled table (the kit's and the app's). A later line with the same English
  /// text replaces an earlier one.
  void register(Iterable<HlText> table) {
    for (final HlText t in table) {
      _byEnglish[t.context.isEmpty ? t.en : '${t.context}|${t.en}'] = t;
    }
  }

  /// lineFor returns the bundled line for an English text, if any (tests use it).
  HlText? lineFor(String english) => _byEnglish[english];

  /// loadSaved reads the chosen language; on first start it follows the phone's language when that
  /// is Hindi or Marathi.
  Future<void> loadSaved() async {
    final String? saved = await _cache?.read(_cacheKey);
    _lang = saved != null ? HlLang.fromCode(saved) : HlLang.fromCode(PlatformDispatcher.instance.locale.languageCode);
  }

  /// setLang switches the language, keeps the choice, and loads the admin's wording for it.
  Future<void> setLang(HlLang lang, {ExperienceRepo? repo}) async {
    if (lang == _lang) {
      return;
    }
    _lang = lang;
    _own = <String, String>{};
    _adminEnglish = <String, String>{};
    notifyListeners();
    await _cache?.write(_cacheKey, lang.code);
    if (repo != null) {
      await refresh(repo, _version);
    }
  }

  /// refresh loads the admin's wording for the chosen language ([version] comes from the start
  /// call; the repository skips the network when it already has that version). A failure keeps
  /// the bundled lines.
  Future<void> refresh(ExperienceRepo repo, int version) async {
    _version = version;
    final HlLang asked = _lang;
    try {
      final TextsAnswer a = await repo.texts(asked.code, version);
      if (asked != _lang) {
        return; // the person switched again meanwhile
      }
      applyAdmin(a);
    } on Object {
      // keep what we have
    }
  }

  /// applyAdmin takes the server's answer: lines it filled in from English are kept apart so the
  /// bundled Hindi/Marathi wording wins over an English stand-in.
  void applyAdmin(TextsAnswer a) {
    final Map<String, String> own = <String, String>{};
    final Map<String, String> english = <String, String>{};
    a.texts.forEach((String k, String v) {
      if (v.isEmpty) {
        return;
      }
      (a.missing.contains(k) ? english : own)[k] = v;
    });
    _own = own;
    _adminEnglish = english;
    notifyListeners();
  }

  /// text returns [english] in the chosen language with {placeholders} filled from [args].
  String text(String english, [Map<String, Object?>? args, String context = '']) {
    final HlText? line = _byEnglish[context.isEmpty ? english : '$context|$english'];
    String out;
    if (line == null) {
      out = english;
    } else {
      out = _own[line.key] ?? _bundled(line) ?? _adminEnglish[line.key] ?? line.en;
    }
    if (args != null && args.isNotEmpty) {
      args.forEach((String k, Object? v) => out = out.replaceAll('{$k}', '${v ?? ''}'));
    }
    return out;
  }

  /// _bundled is the bundled wording in the chosen language (null for English or when empty, so
  /// the admin's English can still apply).
  String? _bundled(HlText line) {
    if (_lang == HlLang.en) {
      return null;
    }
    final String s = line.of(_lang);
    return s.isEmpty ? null : s;
  }

  /// textByKey returns a line by its admin key (for lines that exist only on the server), or
  /// [fallback] when the server has none.
  String textByKey(String key, String fallback) => _own[key] ?? _adminEnglish[key] ?? fallback;
}

/// tr returns [english] in the app's chosen language, with {placeholders} filled from [args].
/// Write the English line as it should read: `tr('Only {n} left at this store', {'n': 3})`.
String tr(String english, [Map<String, Object?>? args]) => HlStrings.current.text(english, args);

/// trIn returns [english] in the chosen language for one meaning ([context]) of a word that has
/// two, like `trIn('address', 'Home')`. Unknown text (a label the person typed) comes back as is.
String trIn(String context, String english) => HlStrings.current.text(english, null, context);

/// langCode is the chosen language's code ("en", "hi", "mr"), for server texts that carry all
/// three languages (tab titles, category names, banners).
String get langCode => HlStrings.current.lang.code;

/// LanguageRebuilder rebuilds the whole app when the language changes, so every line (even in
/// widgets that were const before) is read again. Put it just above MaterialApp.
class LanguageRebuilder extends StatefulWidget {
  /// Creates the rebuilder.
  const LanguageRebuilder({super.key, required this.strings, required this.builder});

  /// strings is the app's language holder.
  final HlStrings strings;

  /// builder builds the app for a language.
  final Widget Function(BuildContext context, HlLang lang) builder;

  @override
  State<LanguageRebuilder> createState() => _LanguageRebuilderState();
}

/// _LanguageRebuilderState listens and marks every element below for rebuild.
class _LanguageRebuilderState extends State<LanguageRebuilder> {
  @override
  void initState() {
    super.initState();
    widget.strings.addListener(_changed);
  }

  @override
  void didUpdateWidget(LanguageRebuilder old) {
    super.didUpdateWidget(old);
    if (old.strings != widget.strings) {
      old.strings.removeListener(_changed);
      widget.strings.addListener(_changed);
    }
  }

  @override
  void dispose() {
    widget.strings.removeListener(_changed);
    super.dispose();
  }

  /// _changed rebuilds this widget and every element under it (pages kept by the router too).
  void _changed() {
    if (!mounted) {
      return;
    }
    setState(() {});
    void mark(Element e) {
      e.markNeedsBuild();
      e.visitChildren(mark);
    }

    (context as Element).visitChildren(mark);
  }

  @override
  Widget build(BuildContext context) => widget.builder(context, widget.strings.lang);
}
