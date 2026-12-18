// Small shared pieces of the Partner app: the plain not-found page (a switched-off service looks
// exactly like a page that never existed), private photos read with the sign-in, the camera upload,
// re-issued sign-in tokens, service icons and a few word helpers.

import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import 'screens/money.dart';
import 'screens/products.dart';
import 'state.dart';

/// NotFoundPage is the one view for anything that is not there, including a service that is off.
class NotFoundPage extends StatelessWidget {
  /// Creates the page.
  const NotFoundPage({super.key});

  @override
  Widget build(BuildContext context) => HlPage(
        title: '',
        onBack: () => context.go('/today'),
        body: Center(
          child: StateMessage(
            key: const ValueKey<String>('not-found'),
            lottieKey: 'all.empty_search',
            title: tr('We could not find that page.'),
            body: tr('The link may be old. Your shop\'s work is on Today.'),
            action: tr('Go to Today'),
            onAction: () => context.go('/today'),
          ),
        ),
      );
}

/// ServiceGated shows [child] only when the store may work in one of [keys] (or, with [soldAs],
/// any service sold that way); otherwise the plain not-found page, and nothing is asked for.
class ServiceGated extends ConsumerWidget {
  /// Creates the gate.
  const ServiceGated({super.key, this.keys = const <String>{}, this.soldAs = '', required this.child});

  /// keys are the service keys that open the page.
  final Set<String> keys;

  /// soldAs opens the page for any service sold this way ('booking').
  final String soldAs;

  /// child is the page.
  final Widget child;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final AsyncValue<List<Map<String, dynamic>>> mine = ref.watch(myServicesProvider);
    return mine.when(
      data: (List<Map<String, dynamic>> list) => worksIn(list, keys: keys, soldAs: soldAs) ? child : const NotFoundPage(),
      loading: () => const Scaffold(body: Center(child: SkeletonBox(height: 120))),
      error: (Object e, _) => const NotFoundPage(),
    );
  }
}

/// worksIn reports whether the store's visible services include one of [keys] or one sold as [soldAs].
bool worksIn(List<Map<String, dynamic>> services, {Set<String> keys = const <String>{}, String soldAs = ''}) => services.any(
    (Map<String, dynamic> s) => keys.contains(asString(s['key'])) || (soldAs.isNotEmpty && asString(s['sold_as']) == soldAs));

/// serviceIcon is a service's icon in onboarding and menus.
IconData serviceIcon(String key) => switch (key) {
      'essentials' => FluentIcons.shopping_bag_24_regular,
      'electronics' => FluentIcons.phone_24_regular,
      'fashion' => FluentIcons.clothes_hanger_24_regular,
      'stationery_toys' => FluentIcons.puzzle_piece_24_regular,
      'home' => FluentIcons.couch_24_regular,
      'garden_farm' => FluentIcons.plant_grass_24_regular,
      'grooming' => FluentIcons.cut_24_regular,
      'repairs' => FluentIcons.wrench_24_regular,
      'pet_care' => FluentIcons.animal_dog_24_regular,
      'scrap' => FluentIcons.bin_recycle_24_regular,
      'printing' => FluentIcons.print_24_regular,
      'legal_docs' => FluentIcons.gavel_24_regular,
      'healthcare' => FluentIcons.pill_24_regular,
      'community' => FluentIcons.people_community_24_regular,
      'food' => FluentIcons.food_24_regular,
      _ => FluentIcons.building_shop_24_regular,
    };

/// serviceName is a service's name in the chosen language (server data in three languages).
String serviceName(Map<String, dynamic> s) =>
    Localised.fromJson(<String, String>{'en': asString(s['name_en']), 'hi': asString(s['name_hi']), 'mr': asString(s['name_mr'])}).of(langCode);

/// adoptTokens saves the new sign-in the server issued after the business or store changed, and
/// forgets everything read for the old one.
Future<void> adoptTokens(WidgetRef ref, Map<String, dynamic> out) async {
  final Map<String, dynamic> pair = asMap(out['tokens']);
  if (pair.isNotEmpty) {
    await ref.read(servicesProvider).tokens.savePair(pair);
  }
  refreshAll(ref);
}

/// refreshAll forgets every cached store read (after a switch, a sign-in or a new store).
void refreshAll(WidgetRef ref) {
  ref.invalidate(meProvider);
  ref.invalidate(storeProvider);
  ref.invalidate(boardProvider);
  ref.invalidate(posDayProvider);
  ref.invalidate(myServicesProvider);
  ref.invalidate(creditsProvider);
  ref.invalidate(refundsProvider);
  ref.invalidate(returnsProvider);
  ref.invalidate(depositsProvider);
  ref.invalidate(pilotDuesProvider);
  ref.invalidate(invoicesProvider);
  ref.invalidate(stockListProvider);
}

/// takePhoto takes a photo with the camera and uploads it for [purpose] ("proof", "product",
/// "hero"); returns the media id, or null when cancelled or refused.
Future<String?> takePhoto(BuildContext context, WidgetRef ref, {String purpose = 'proof'}) async {
  final HlServices s = ref.read(servicesProvider);
  final TakenPhoto? photo = await s.camera.take();
  if (photo == null) {
    return null;
  }
  try {
    final Map<String, dynamic> media = await s.api.uploadImage(photo.bytes, filename: photo.name, purpose: purpose);
    final String id = asString(media['id']);
    return id.isEmpty ? null : id;
  } on ApiError catch (e) {
    if (context.mounted) {
      showHlToast(context, e.message, error: true);
    }
    return null;
  }
}

/// ApiPhoto shows one private photo read from [path] with the sign-in; tap opens it larger. A photo
/// that cannot be read shows a plain placeholder, never an error.
class ApiPhoto extends ConsumerStatefulWidget {
  /// Creates the photo.
  const ApiPhoto({super.key, required this.path, required this.label, this.size = 88});

  /// path is the API path that sends the bytes.
  final String path;

  /// label is read by screen readers.
  final String label;

  /// size is the square's side.
  final double size;

  @override
  ConsumerState<ApiPhoto> createState() => _ApiPhotoState();
}

/// _ApiPhotoState reads the bytes once.
class _ApiPhotoState extends ConsumerState<ApiPhoto> {
  /// _bytes is the request.
  late final Future<List<int>> _bytes = ref.read(apiProvider).getBytes(widget.path);

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return FutureBuilder<List<int>>(
      future: _bytes,
      builder: (BuildContext c, AsyncSnapshot<List<int>> snap) {
        final List<int>? data = snap.data;
        final Widget inner = data == null || data.isEmpty
            ? Container(color: t.colors.recess, child: Icon(FluentIcons.image_24_regular, color: t.colors.muted))
            : Image.memory(Uint8List.fromList(data), fit: BoxFit.cover, gaplessPlayback: true, errorBuilder: (_, _, _) => Container(color: t.colors.recess));
        return Semantics(
          label: widget.label,
          image: true,
          child: GestureDetector(
            onTap: data == null || data.isEmpty
                ? null
                : () => showHlSheet<void>(context, builder: (BuildContext s) => InteractiveViewer(child: Image.memory(Uint8List.fromList(data), fit: BoxFit.contain))),
            child: ClipRRect(borderRadius: BorderRadius.circular(t.radius.md), child: SizedBox.square(dimension: widget.size, child: inner)),
          ),
        );
      },
    );
  }
}

/// TextBox is a labelled text field with the app's spacing.
class TextBox extends StatelessWidget {
  /// Creates the field.
  const TextBox({super.key, required this.controller, required this.label, this.keyboard, this.max, this.hint, this.onChanged, this.obscure = false, this.example, this.note, this.lines = 1});

  /// controller holds the text.
  final TextEditingController controller;

  /// label names the field.
  final String label;

  /// keyboard is the keyboard type.
  final TextInputType? keyboard;

  /// max is the longest text allowed.
  final int? max;

  /// hint is an example shown inside the empty field.
  final String? hint;

  /// onChanged runs on every change.
  final ValueChanged<String>? onChanged;

  /// obscure hides the text (bank account numbers).
  final bool obscure;

  /// example is a sample answer shown under the box as "e.g. …" (already translated).
  final String? example;

  /// note says under the box what it is for, or who pays whom (already translated).
  final String? note;

  /// lines is how tall the box is (1 for a single line).
  final int lines;

  @override
  Widget build(BuildContext context) => Padding(
        padding: EdgeInsets.only(top: context.hl.space.sm),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, mainAxisSize: MainAxisSize.min, children: <Widget>[
          TextField(
            controller: controller,
            keyboardType: lines > 1 ? TextInputType.multiline : keyboard,
            maxLength: max,
            minLines: lines > 1 ? lines : null,
            maxLines: lines > 1 ? lines + 2 : 1,
            obscureText: obscure,
            onChanged: onChanged,
            decoration: InputDecoration(labelText: label, hintText: hint, counterText: ''),
          ),
          HlFieldNote(example: example, note: note),
        ]),
      );
}

/// ChoiceBox lets the owner pick one answer from a fixed list: a row of chips when the list is
/// short, or a "Choose one" button that opens the full list when it is long. Nothing to type.
class ChoiceBox extends StatelessWidget {
  /// Creates the box. Options are shown through tr(), so translated words show where known.
  const ChoiceBox({super.key, required this.label, required this.options, required this.value, required this.onChanged, this.note, this.example});

  /// label names the question.
  final String label;

  /// options are the answers to choose from (stored as written).
  final List<String> options;

  /// value is the chosen answer ('' for none).
  final String value;

  /// onChanged runs with the new answer ('' when the owner clears it).
  final ValueChanged<String> onChanged;

  /// note and example show under the box like on TextBox.
  final String? note, example;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Padding(
      padding: EdgeInsets.only(top: t.space.md),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: <Widget>[
        Text(label, style: t.type.label),
        SizedBox(height: t.space.xs),
        if (options.length <= 8)
          Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
            for (final String o in options) HlChip(label: tr(o), selected: value == o, onTap: () => onChanged(value == o ? '' : o)),
          ])
        else
          SecondaryButton(
            label: value.isEmpty ? tr('Choose one') : tr(value),
            icon: FluentIcons.chevron_down_24_regular,
            compact: true,
            onPressed: () async {
              final String? got = await showModalBottomSheet<String>(
                context: context,
                showDragHandle: true,
                builder: (BuildContext c) => SafeArea(
                  child: ListView(shrinkWrap: true, children: <Widget>[
                    Padding(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.sm), child: Text(label, style: t.type.heading)),
                    for (final String o in options)
                      InkWell(
                        onTap: () => Navigator.of(c).pop(o),
                        child: Padding(
                          padding: EdgeInsets.symmetric(horizontal: t.space.lg, vertical: t.space.md),
                          child: Row(children: <Widget>[
                            Expanded(child: Text(tr(o), style: t.type.body)),
                            if (o == value) Icon(FluentIcons.checkmark_24_regular, color: t.colors.accent, size: 20),
                          ]),
                        ),
                      ),
                  ]),
                ),
              );
              if (got != null) {
                onChanged(got);
              }
            },
          ),
        HlFieldNote(example: example, note: note),
      ]),
    );
  }
}

/// SwitchRow is a labelled on/off switch that is safe inside cards (no ListTile ink to hide).
class SwitchRow extends StatelessWidget {
  /// Creates the row.
  const SwitchRow({super.key, required this.label, required this.value, required this.onChanged});

  /// label says what the switch does.
  final String label;

  /// value is on or off.
  final bool value;

  /// onChanged runs with the new value (null disables the switch).
  final ValueChanged<bool>? onChanged;

  @override
  Widget build(BuildContext context) => MergeSemantics(
        child: Padding(
          padding: EdgeInsets.symmetric(vertical: context.hl.space.xs),
          child: Row(children: <Widget>[
            Expanded(child: Text(label, style: context.hl.type.label)),
            Switch(value: value, onChanged: onChanged),
          ]),
        ),
      );
}

/// EqualChoices shows two answers with the same weight, one above the other, so long words (and
/// Hindi/Marathi) always fit and neither looks like the "right" one.
class EqualChoices extends StatelessWidget {
  /// Creates the pair.
  const EqualChoices({super.key, required this.first, required this.second});

  /// first and second are the two buttons.
  final Widget first, second;

  @override
  Widget build(BuildContext context) => Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[first, SizedBox(height: context.hl.space.sm), second]);
}

/// rupeesToPaise reads "120" or "120.50" typed in rupees as paise (null when it is not a sum).
int? rupeesToPaise(String text) {
  final Match? m = RegExp(r'^\s*(\d{1,7})(?:\.(\d{1,2}))?\s*$').firstMatch(text);
  if (m == null) {
    return null;
  }
  final String frac = (m.group(2) ?? '').padRight(2, '0');
  return int.parse(m.group(1)!) * 100 + int.parse(frac);
}

/// asStrings reads a JSON list of text (photo ids, materials); anything else gives an empty list.
List<String> asStrings(Object? value) => value is List ? value.whereType<String>().toList() : <String>[];

/// boolOr reads a yes/no value, using [fallback] when the server did not send one.
bool boolOr(Object? value, bool fallback) => value is bool ? value : fallback;

/// errorText is the message for a failure.
String errorText(Object e) => e is ApiError ? e.message : tr('Something went wrong. Please try again.');

/// dueWords is how long a store has left for something due at [due] ("12 h left", "Overdue").
String dueWords(DateTime? due) {
  if (due == null) {
    return '';
  }
  final Duration left = due.difference(DateTime.now());
  if (left.isNegative) {
    return tr('Overdue');
  }
  if (left.inHours >= 1) {
    return tr('{h} h left', {'h': left.inHours});
  }
  return tr('{m} min left', {'m': left.inMinutes.clamp(1, 59)});
}
