// Bag labels for the multi-bag handover: the store enters the label of every bag it packed when it
// marks an order ready, and the rider enters the same labels at pickup (the server checks they
// match, so no bag is left at the counter). Labels are typed from the sticker on each bag: 6 to 40
// capital letters, digits or dashes, each once, at most 20.

import 'package:fluentui_system_icons/fluentui_system_icons.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../i18n/strings.dart';
import '../theme/hl_theme.dart';
import 'buttons.dart';

/// bagLabelPattern is one well-formed bag label (the server's rule).
final RegExp bagLabelPattern = RegExp(r'^[A-Z0-9-]{6,40}$');

/// maxBagLabels is the most bags one order may have.
const int maxBagLabels = 20;

/// cleanBagLabels trims and upper-cases [raw], drops empty ones, and returns them, or an error line
/// when one is malformed or repeated (null error = fine).
(List<String>, String?) cleanBagLabels(List<String> raw) {
  final List<String> out = <String>[];
  for (final String r in raw) {
    final String q = r.trim().toUpperCase();
    if (q.isEmpty) {
      continue;
    }
    if (!bagLabelPattern.hasMatch(q)) {
      return (out, tr('“{label}” is not a bag label (6 to 40 letters, digits or dashes).', {'label': q}));
    }
    if (out.contains(q)) {
      return (out, tr('“{label}” is entered twice.', {'label': q}));
    }
    out.add(q);
  }
  if (out.length > maxBagLabels) {
    return (out, tr('An order has at most 20 bags.'));
  }
  return (out, null);
}

/// BagLabelsForm asks for the bag labels and pops the cleaned list. [expected] is how many bags
/// the order has (0 when the store is deciding); the form starts with that many boxes.
class BagLabelsForm extends StatefulWidget {
  /// Creates the form.
  const BagLabelsForm({super.key, required this.title, required this.body, required this.confirm, this.expected = 0});

  /// title heads the sheet.
  final String title;

  /// body says what to do.
  final String body;

  /// confirm is the button's word.
  final String confirm;

  /// expected is the number of bags to enter (0 = any, at least one).
  final int expected;

  @override
  State<BagLabelsForm> createState() => _BagLabelsFormState();
}

class _BagLabelsFormState extends State<BagLabelsForm> {
  late final List<TextEditingController> _boxes =
      List<TextEditingController>.generate(widget.expected > 0 ? widget.expected : 1, (_) => TextEditingController());
  String? _error;

  @override
  void dispose() {
    for (final TextEditingController c in _boxes) {
      c.dispose();
    }
    super.dispose();
  }

  void _done() {
    final (List<String> labels, String? error) = cleanBagLabels(<String>[for (final TextEditingController c in _boxes) c.text]);
    final String? missing = labels.isEmpty
        ? tr('Enter the label of at least one bag.')
        : (widget.expected > 0 && labels.length != widget.expected ? tr('This order has {n} bags. Enter every label.', {'n': '${widget.expected}'}) : null);
    if (error != null || missing != null) {
      setState(() => _error = error ?? missing);
      return;
    }
    Navigator.of(context).pop(labels);
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.lg, t.space.sm, t.space.lg, t.space.lg + MediaQuery.viewInsetsOf(context).bottom),
      child: SingleChildScrollView(
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, mainAxisSize: MainAxisSize.min, children: <Widget>[
          Text(widget.title, style: t.type.title),
          SizedBox(height: t.space.xs),
          Text(widget.body, style: t.type.body),
          SizedBox(height: t.space.md),
          for (int i = 0; i < _boxes.length; i++)
            Padding(
              padding: EdgeInsets.only(bottom: t.space.sm),
              child: TextField(
                controller: _boxes[i],
                autofocus: i == 0,
                textCapitalization: TextCapitalization.characters,
                inputFormatters: <TextInputFormatter>[FilteringTextInputFormatter.allow(RegExp(r'[A-Za-z0-9-]')), LengthLimitingTextInputFormatter(40)],
                decoration: InputDecoration(
                  labelText: tr('Bag {n}', {'n': '${i + 1}'}),
                  hintText: 'HLB-0001',
                  border: const OutlineInputBorder(),
                  suffixIcon: widget.expected == 0 && _boxes.length > 1
                      ? IconButton(
                          tooltip: tr('Remove bag {n}', {'n': '${i + 1}'}),
                          icon: const Icon(FluentIcons.dismiss_24_regular),
                          onPressed: () => setState(() => _boxes.removeAt(i).dispose()),
                        )
                      : null,
                ),
              ),
            ),
          if (widget.expected == 0 && _boxes.length < maxBagLabels)
            Align(
              alignment: Alignment.centerLeft,
              child: TextButton.icon(
                onPressed: () => setState(() => _boxes.add(TextEditingController())),
                icon: const Icon(FluentIcons.add_24_regular),
                label: Text(tr('Add another bag')),
              ),
            ),
          if (_error != null)
            Padding(
              padding: EdgeInsets.only(top: t.space.xs),
              child: Text(_error!, style: t.type.caption.copyWith(color: t.colors.danger)),
            ),
          SizedBox(height: t.space.md),
          PrimaryPill(label: widget.confirm, onPressed: _done),
        ]),
      ),
    );
  }
}
