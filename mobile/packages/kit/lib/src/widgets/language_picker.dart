// Language picker: English / हिंदी / मराठी, each written in its own script so anyone can find
// theirs. Switching rebuilds the whole app at once (LanguageRebuilder) and then quietly loads the
// admin's wording for that language.

import 'package:flutter/material.dart';

import '../api/experience_repo.dart';
import '../i18n/strings.dart';
import 'tabs.dart';

/// LanguagePicker switches the app's language.
class LanguagePicker extends StatelessWidget {
  /// Creates a picker. [repo] loads the admin's wording after a switch (optional).
  const LanguagePicker({super.key, required this.strings, this.repo});

  /// strings holds the chosen language.
  final HlStrings strings;

  /// repo is the start-call repository used to fetch the admin's wording.
  final ExperienceRepo? repo;

  @override
  Widget build(BuildContext context) {
    return Semantics(
      label: tr('Language'),
      child: ListenableBuilder(
        listenable: strings,
        builder: (BuildContext c, _) => SegmentTabs(
          labels: <String>[for (final HlLang l in HlLang.values) l.nativeName],
          index: strings.lang.index,
          onChanged: (int i) => strings.setLang(HlLang.values[i], repo: repo),
        ),
      ),
    );
  }
}
