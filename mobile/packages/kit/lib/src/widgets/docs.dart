// The Docs shell's pieces (Healthcare prescriptions, Legal & Docs papers): a screen guard that
// hides sensitive pages from screenshots and the app switcher, the upload ring around a paper's
// thumbnail (upload progress, then the pharmacist's answer — it never claims to read the paper), and
// one calm card per paper. Sensitive files are never cached on the phone by these widgets.

import 'package:flutter/material.dart';
import 'package:fluentui_system_icons/fluentui_system_icons.dart';
import 'package:flutter/services.dart';

import '../i18n/strings.dart';
import '../theme/hl_theme.dart';
import 'cards.dart';

/// secureChannel is the Android "hl/secure" channel (MainActivity): on/off for FLAG_SECURE, which
/// blanks the page in screenshots and the recent-apps switcher.
const MethodChannel secureChannel = MethodChannel('hl/secure');

/// SecureScreen keeps [child] out of screenshots and the app switcher while it is shown (Android;
/// other platforms show it normally). Nested guards count, so leaving one inner page never uncovers
/// an outer one.
class SecureScreen extends StatefulWidget {
  /// Creates the guard.
  const SecureScreen({super.key, required this.child});

  /// child is the sensitive page.
  final Widget child;

  /// _open counts the guards on screen.
  static int _open = 0;

  @override
  State<SecureScreen> createState() => _SecureScreenState();
}

/// _SecureScreenState turns the flag on with the first guard and off with the last.
class _SecureScreenState extends State<SecureScreen> {
  @override
  void initState() {
    super.initState();
    if (SecureScreen._open++ == 0) {
      _set(true);
    }
  }

  @override
  void dispose() {
    if (--SecureScreen._open == 0) {
      _set(false);
    }
    super.dispose();
  }

  /// _set asks Android to change the flag (missing on other platforms and in tests: ignored).
  static Future<void> _set(bool on) async {
    try {
      await secureChannel.invokeMethod<void>(on ? 'on' : 'off');
    } on MissingPluginException {
      // not Android
    } on PlatformException {
      // the page still works; only the switcher preview is not hidden
    }
  }

  @override
  Widget build(BuildContext context) => widget.child;
}

/// ScanState is where a paper is: uploading, waiting for the pharmacist, checked or refused.
enum ScanState {
  /// uploading is the file on its way.
  uploading,

  /// waiting is uploaded, not checked yet (or nothing to check).
  waiting,

  /// verified is checked by the pharmacist.
  verified,

  /// refused needs a clearer photo or a new prescription.
  refused,
}

/// scanWords is the plain status line under a [ScanRing].
String scanWords(ScanState s) => switch (s) {
      ScanState.uploading => tr('Uploading securely…'),
      ScanState.waiting => tr('Waiting for the pharmacist'),
      ScanState.verified => tr('Checked by the pharmacist'),
      ScanState.refused => tr('Needs a clearer photo or a new prescription'),
    };

/// ScanRing is a ring around a paper's icon: it fills with the upload's progress, then shows the
/// pharmacist's answer. It never suggests the app reads the paper.
class ScanRing extends StatelessWidget {
  /// Creates the ring. [progress] is 0..1 while uploading (null = unknown).
  const ScanRing({super.key, required this.state, this.progress, this.size = 120, this.showLabel = true});

  /// state is where the paper is.
  final ScanState state;

  /// progress is the upload's share done.
  final double? progress;

  /// size is the ring's diameter.
  final double size;

  /// showLabel shows the status line under the ring (off when the card already says it).
  final bool showLabel;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color c = switch (state) {
      ScanState.uploading || ScanState.waiting => t.colors.accent,
      ScanState.verified => t.colors.success,
      ScanState.refused => t.colors.danger,
    };
    final IconData icon = switch (state) {
      ScanState.uploading => FluentIcons.arrow_upload_24_regular,
      ScanState.waiting => FluentIcons.hourglass_half_24_regular,
      ScanState.verified => FluentIcons.checkmark_starburst_24_filled,
      ScanState.refused => FluentIcons.error_circle_24_regular,
    };
    return Semantics(
      label: scanWords(state),
      child: Column(mainAxisSize: MainAxisSize.min, children: <Widget>[
        SizedBox(
          width: size,
          height: size,
          child: Stack(alignment: Alignment.center, children: <Widget>[
            SizedBox.expand(
              child: CircularProgressIndicator(
                value: state == ScanState.uploading ? progress : 1,
                strokeWidth: 6,
                color: c,
                backgroundColor: t.colors.tint(c, 0.16),
              ),
            ),
            Container(
              width: size * 0.62,
              height: size * 0.62,
              decoration: BoxDecoration(color: t.colors.tint(c, 0.14), shape: BoxShape.circle),
              child: Icon(icon, color: c, size: size * 0.3),
            ),
          ]),
        ),
        if (showLabel) ...<Widget>[
          SizedBox(height: t.space.sm),
          Text(scanWords(state), textAlign: TextAlign.center, style: t.type.label.copyWith(color: c)),
        ],
      ]),
    );
  }
}

/// DocumentTile is one paper: what it is, its pages or size, and up to two equal actions (Open and
/// Erase, for example). The file itself is opened only on tap.
class DocumentTile extends StatelessWidget {
  /// Creates the tile.
  const DocumentTile({super.key, required this.title, required this.subtitle, this.icon = FluentIcons.document_text_24_regular, this.status, this.actions = const <Widget>[]});

  /// title is what the paper is ("Affidavit", "Prescription for Mother").
  final String title;

  /// subtitle is the date, pages or size.
  final String subtitle;

  /// icon is the paper's symbol.
  final IconData icon;

  /// status is an optional pill (Waiting, Checked).
  final Widget? status;

  /// actions are buttons under the tile, laid out with equal widths.
  final List<Widget> actions;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlCard(
      padding: EdgeInsets.all(t.space.md),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        Row(children: <Widget>[
          IconBadge(icon: icon, colour: t.colors.accent, size: 40),
          SizedBox(width: t.space.md),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text(title, style: t.type.label, maxLines: 2, overflow: TextOverflow.ellipsis),
              Text(subtitle, style: t.type.caption.copyWith(color: t.colors.ink2)),
            ]),
          ),
          ?status,
        ]),
        if (actions.isNotEmpty) ...<Widget>[
          SizedBox(height: t.space.sm),
          Row(children: <Widget>[
            for (int i = 0; i < actions.length; i++) ...<Widget>[
              if (i > 0) SizedBox(width: t.space.sm),
              Expanded(child: actions[i]),
            ],
          ]),
        ],
      ]),
    );
  }
}

/// EncryptionNote is the plain line under a sensitive upload.
class EncryptionNote extends StatelessWidget {
  /// Creates the note with [text] (who can open the file).
  const EncryptionNote({super.key, required this.text});

  /// text says who can open the file.
  final String text;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
      Icon(FluentIcons.lock_closed_24_filled, size: 16, color: t.colors.success),
      SizedBox(width: t.space.xs),
      Expanded(child: Text(text, style: t.type.caption.copyWith(color: t.colors.ink2))),
    ]);
  }
}
