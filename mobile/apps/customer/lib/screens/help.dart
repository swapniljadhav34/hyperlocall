// Help, safety and the smaller account pages, in the places quick-commerce apps keep them:
// Help & support (contacts, raise an issue, tickets with chat), Refer & earn, Logged-in devices,
// Price and stock alerts, SOS contacts, Offers near you, a tag's landing page, rider dues to pay,
// and the read-only view of a trip someone shared. Each has its mascot pose and a Studio slot
// where merchandising belongs.

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';
import '../ui/common.dart';
import '../ui/sdui_scope.dart';

/// installId is this install's own random id (kept on the phone), for one-per-device rules such as
/// a referral claim or a waitlist sign-up. It is never the phone's hardware id.
Future<String> installId(WidgetRef ref) async {
  final KeyValueCache cache = ref.read(servicesProvider).cache;
  final String? have = await cache.read('install.id');
  if (have != null && have.isNotEmpty) {
    return have;
  }
  final String id = newId();
  await cache.write('install.id', id);
  return id;
}

/// shareText opens WhatsApp (or whatever handles the link) with [text], and copies it too.
Future<void> shareText(BuildContext context, String text) async {
  await Clipboard.setData(ClipboardData(text: text));
  final bool opened = await openExternal('https://wa.me/?text=${Uri.encodeComponent(text)}');
  if (!opened && context.mounted) {
    showHlToast(context, tr('Copied. Paste it in any chat.'));
  }
}

/// _Empty is an empty state with a mascot pose.
class _Empty extends StatelessWidget {
  const _Empty({required this.pose, required this.title, this.body});
  final String pose;
  final String title;
  final String? body;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 28, horizontal: 24),
      child: Column(children: <Widget>[
        MascotView(pose: pose, size: 140, motion: MascotMotion.popIn),
        const SizedBox(height: 12),
        Text(title, textAlign: TextAlign.center, style: t.type.title),
        if (body != null) Padding(padding: const EdgeInsets.only(top: 6), child: Text(body!, textAlign: TextAlign.center, style: t.type.body.copyWith(color: t.colors.ink2))),
      ]),
    );
  }
}

/// _Card is the white rounded card the account pages use.
class _Card extends StatelessWidget {
  const _Card({required this.child, this.onTap});
  final Widget child;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final Widget box = Container(
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: context.hl.colors.surface,
        borderRadius: BorderRadius.circular(18),
        border: Border.all(color: HlBrand.lavenderLine.withValues(alpha: 0.7)),
        boxShadow: <BoxShadow>[BoxShadow(color: HlBrand.indigo.withValues(alpha: 0.05), blurRadius: 10, offset: const Offset(0, 3))],
      ),
      child: child,
    );
    return onTap == null ? box : Pressable(onTap: onTap!, child: box);
  }
}

class _Field extends StatelessWidget {
  const _Field({required this.controller, required this.hint, this.lines = 1, this.keyboard, this.max});
  final TextEditingController controller;
  final String hint;
  final int lines;
  final TextInputType? keyboard;
  final int? max;

  @override
  Widget build(BuildContext context) => Container(
        padding: const EdgeInsets.symmetric(horizontal: 12),
        decoration: BoxDecoration(color: HlBrand.lavender.withValues(alpha: 0.55), borderRadius: BorderRadius.circular(14)),
        child: TextField(
          controller: controller,
          minLines: lines,
          maxLines: lines == 1 ? 1 : lines + 2,
          maxLength: max,
          keyboardType: keyboard,
          decoration: InputDecoration(border: InputBorder.none, hintText: hint, counterText: ''),
        ),
      );
}

// ── Help & support ──────────────────────────────────────────────────────────────────────────────

/// supportCategoryWords names a ticket category (server: support categories).
String supportCategoryWords(String c) => switch (c) {
      'order' => tr('An order'),
      'payment' => tr('A payment'),
      'refund' => tr('A refund'),
      'delivery' => tr('Delivery'),
      'booking' => tr('A booking'),
      'account' => tr('My account'),
      'safety' => tr('Safety'),
      'privacy' => tr('Privacy'),
      _ => tr('Something else'),
    };

/// SupportScreen is Help & support: call or write to us, raise an issue (about an order when
/// opened from one), and the person's tickets.
class SupportScreen extends ConsumerStatefulWidget {
  /// Creates the page. [orderId] pre-fills the order an issue is about.
  const SupportScreen({super.key, this.orderId});

  /// orderId is the order the issue is about ("" when none).
  final String? orderId;

  @override
  ConsumerState<SupportScreen> createState() => _SupportScreenState();
}

class _SupportScreenState extends ConsumerState<SupportScreen> {
  late Future<List<Map<String, dynamic>>> _load = _fetch();

  Future<List<Map<String, dynamic>>> _fetch() async {
    final HlApi api = ref.read(apiProvider);
    final List<Map<String, dynamic>> out = await Future.wait(<Future<Map<String, dynamic>>>[
      api.get('/v1/support/contacts', signedIn: false),
      api.get('/v1/support/tickets'),
    ]);
    return out;
  }

  @override
  void initState() {
    super.initState();
    if ((widget.orderId ?? '').isNotEmpty) {
      WidgetsBinding.instance.addPostFrameCallback((_) => _raise());
    }
  }

  Future<void> _raise() async {
    final String? id = await showHlSheet<String>(context, builder: (BuildContext c) => _RaiseSheet(orderId: widget.orderId ?? ''));
    if (id != null && mounted) {
      setState(() => _load = _fetch());
      context.push('/support/$id');
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return PageFrame(
      title: tr('Help and support'),
      routeName: 'support',
      bottom: PrimaryPill(label: tr('Raise an issue'), icon: FluentIcons.chat_add_24_regular, onPressed: _raise),
      body: Loaded<List<Map<String, dynamic>>>(
        future: _load,
        onRetry: () => setState(() => _load = _fetch()),
        builder: (BuildContext c, List<Map<String, dynamic>> out) {
          final Map<String, dynamic> contacts = out[0];
          final List<Map<String, dynamic>> tickets = asMapList(out[1]['tickets']);
          final Map<String, dynamic> officer = asMap(contacts['grievance_officer']);
          final String phone = asString(contacts['phone']);
          final String email = asString(contacts['email']);
          return ListView(padding: const EdgeInsets.fromLTRB(16, 16, 16, 24), children: <Widget>[
            const SlotView(slotKey: 'slot:support:top_banner'),
            Row(children: <Widget>[
              if (phone.isNotEmpty)
                Expanded(child: _ContactTile(icon: FluentIcons.call_24_regular, title: tr('Call us'), sub: phone, onTap: () => openExternal('tel:$phone'))),
              if (phone.isNotEmpty && email.isNotEmpty) const SizedBox(width: 10),
              if (email.isNotEmpty)
                Expanded(child: _ContactTile(icon: FluentIcons.mail_24_regular, title: tr('Write to us'), sub: email, onTap: () => openExternal('mailto:$email'))),
            ]),
            const SizedBox(height: 18),
            Text(tr('Your tickets'), style: t.type.heading),
            const SizedBox(height: 8),
            if (tickets.isEmpty)
              _Empty(pose: MascotPose.customerSupport, title: tr('No open issues.'), body: tr('Raise one and we reply here, usually within a few hours.'))
            else
              for (final Map<String, dynamic> k in tickets)
                Padding(
                  padding: const EdgeInsets.only(bottom: 10),
                  child: _Card(
                    onTap: () => context.push('/support/${asString(k['id'])}').then((_) => setState(() => _load = _fetch())),
                    child: Row(children: <Widget>[
                      Expanded(
                        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                          Text(asString(k['subject']), maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.label),
                          const SizedBox(height: 2),
                          Text('${asString(k['code'])} · ${supportCategoryWords(asString(k['category']))} · ${whenText(k['created_at'])}', style: t.type.caption),
                        ]),
                      ),
                      _TicketStatus(status: asString(k['status']), overdue: asBool(k['overdue'])),
                    ]),
                  ),
                ),
            if (asString(officer['name']).isNotEmpty) ...<Widget>[
              const SizedBox(height: 14),
              Text(tr('Grievance officer'), style: t.type.label),
              Text('${asString(officer['name'])} · ${asString(officer['email'])}', style: t.type.caption),
            ],
          ]);
        },
      ),
    );
  }
}

class _ContactTile extends StatelessWidget {
  const _ContactTile({required this.icon, required this.title, required this.sub, required this.onTap});
  final IconData icon;
  final String title;
  final String sub;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) => _Card(
        onTap: onTap,
        child: Row(children: <Widget>[
          Container(
            width: 38,
            height: 38,
            decoration: BoxDecoration(color: HlBrand.lavender, borderRadius: BorderRadius.circular(12)),
            child: Icon(icon, color: ctaEnd, size: 20),
          ),
          const SizedBox(width: 10),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text(title, style: context.hl.type.label),
              Text(sub, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.hl.type.caption),
            ]),
          ),
        ]),
      );
}

class _TicketStatus extends StatelessWidget {
  const _TicketStatus({required this.status, required this.overdue});
  final String status;
  final bool overdue;

  @override
  Widget build(BuildContext context) {
    final bool closed = status == 'closed' || status == 'resolved';
    final Color c = closed ? context.hl.colors.muted : (overdue ? context.hl.colors.warning : ctaEnd);
    final String words = switch (status) {
      'open' || 'new' => tr('Open'),
      'resolved' => tr('Resolved'),
      'closed' => tr('Closed'),
      _ => tr('In progress'),
    };
    return StatusPill(text: words, colour: c);
  }
}

class _RaiseSheet extends ConsumerStatefulWidget {
  const _RaiseSheet({required this.orderId});
  final String orderId;

  @override
  ConsumerState<_RaiseSheet> createState() => _RaiseSheetState();
}

class _RaiseSheetState extends ConsumerState<_RaiseSheet> {
  static const List<String> _cats = <String>['order', 'payment', 'refund', 'delivery', 'booking', 'account', 'safety', 'privacy', 'other'];
  late String _cat = widget.orderId.isEmpty ? 'other' : 'order';
  final TextEditingController _subject = TextEditingController();
  final TextEditingController _body = TextEditingController();
  bool _grievance = false;
  bool _busy = false;

  @override
  void dispose() {
    _subject.dispose();
    _body.dispose();
    super.dispose();
  }

  Future<void> _send() async {
    if (_subject.text.trim().isEmpty || _body.text.trim().isEmpty) {
      showHlToast(context, tr('Add a short title and what happened.'), error: true);
      return;
    }
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/support/tickets', idempotencyKey: newId(), body: <String, dynamic>{
        'category': _cat,
        'subject': _subject.text.trim(),
        'body': _body.text.trim(),
        if (widget.orderId.isNotEmpty) 'order_id': widget.orderId,
        'grievance': _grievance,
      });
      if (mounted) {
        Navigator.of(context).pop(asString(out['id'], asString(asMap(out['ticket'])['id'])));
      }
    } catch (e) {
      if (mounted) {
        setState(() => _busy = false);
        showHlToast(context, errorText(e), error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Padding(
      padding: EdgeInsets.fromLTRB(18, 18, 18, 18 + MediaQuery.viewInsetsOf(context).bottom),
      child: SingleChildScrollView(
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, mainAxisSize: MainAxisSize.min, children: <Widget>[
          Row(children: <Widget>[
            Expanded(child: Text(tr('What is it about?'), style: t.type.title)),
            const MascotView(pose: MascotPose.customerSupport, size: 56, motion: MascotMotion.popIn),
          ]),
          const SizedBox(height: 10),
          Wrap(spacing: 8, runSpacing: 8, children: <Widget>[
            for (final String k in _cats)
              ChoiceChip(
                label: Text(supportCategoryWords(k)),
                selected: _cat == k,
                onSelected: (_) => setState(() => _cat = k),
                selectedColor: HlBrand.lavender,
                labelStyle: TextStyle(color: _cat == k ? ctaEnd : t.colors.ink, fontWeight: FontWeight.w700),
                side: BorderSide(color: _cat == k ? ctaEnd : HlBrand.lavenderLine),
              ),
          ]),
          const SizedBox(height: 12),
          _Field(controller: _subject, hint: tr('Short title'), max: 120),
          const SizedBox(height: 10),
          _Field(controller: _body, hint: tr('Tell us what happened'), lines: 4, max: 2000),
          SwitchListTile(
            contentPadding: EdgeInsets.zero,
            value: _grievance,
            onChanged: (bool v) => setState(() => _grievance = v),
            title: Text(tr('Make it a formal grievance'), style: t.type.label),
            subtitle: Text(tr('Our grievance officer acknowledges it within 48 hours.'), style: t.type.caption),
          ),
          const SizedBox(height: 6),
          PrimaryPill(label: tr('Send'), icon: FluentIcons.send_24_regular, phase: _busy ? ButtonPhase.loading : ButtonPhase.idle, onPressed: _busy ? null : _send),
        ]),
      ),
    );
  }
}

/// TicketScreen is one ticket as a chat with support.
class TicketScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const TicketScreen({super.key, required this.ticketId});

  /// ticketId is the ticket.
  final String ticketId;

  @override
  ConsumerState<TicketScreen> createState() => _TicketScreenState();
}

class _TicketScreenState extends ConsumerState<TicketScreen> {
  late Future<Map<String, dynamic>> _load = _fetch();
  final TextEditingController _msg = TextEditingController();
  bool _busy = false;

  String get _path => '/v1/support/tickets/${Uri.encodeComponent(widget.ticketId)}';
  Future<Map<String, dynamic>> _fetch() => ref.read(apiProvider).get(_path);

  @override
  void dispose() {
    _msg.dispose();
    super.dispose();
  }

  Future<void> _send() async {
    final String body = _msg.text.trim();
    if (body.isEmpty) {
      return;
    }
    setState(() => _busy = true);
    try {
      await ref.read(apiProvider).post('$_path/messages', body: <String, dynamic>{'body': body});
      _msg.clear();
      setState(() => _load = _fetch());
    } catch (e) {
      if (mounted) {
        showHlToast(context, errorText(e), error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  Future<void> _close() async {
    try {
      await ref.read(apiProvider).post('$_path/close');
      if (mounted) {
        showHlToast(context, tr('Closed. Write again any time and it reopens.'));
        setState(() => _load = _fetch());
      }
    } catch (e) {
      if (mounted) {
        showHlToast(context, errorText(e), error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return PageFrame(
      title: tr('Your ticket'),
      routeName: 'ticket',
      bottom: Row(children: <Widget>[
        Expanded(child: _Field(controller: _msg, hint: tr('Write a message'), max: 2000)),
        const SizedBox(width: 8),
        HlIconButton(icon: FluentIcons.send_24_filled, label: tr('Send'), onPressed: _busy ? null : _send),
      ]),
      body: Loaded<Map<String, dynamic>>(
        future: _load,
        onRetry: () => setState(() => _load = _fetch()),
        builder: (BuildContext c, Map<String, dynamic> out) {
          final Map<String, dynamic> k = asMap(out['ticket']);
          final List<Map<String, dynamic>> msgs = asMapList(out['messages']);
          final bool closed = asString(k['status']) == 'closed';
          return ListView(padding: const EdgeInsets.fromLTRB(16, 14, 16, 20), children: <Widget>[
            _Card(
              child: Row(children: <Widget>[
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                    Text(asString(k['subject']), style: t.type.label),
                    Text('${asString(k['code'])} · ${supportCategoryWords(asString(k['category']))}', style: t.type.caption),
                  ]),
                ),
                _TicketStatus(status: asString(k['status']), overdue: asBool(k['overdue'])),
              ]),
            ),
            const SizedBox(height: 12),
            for (final Map<String, dynamic> m in msgs) _Bubble(mine: asString(m['author_type']) == 'customer' || asString(m['author_type']) == 'user', body: asString(m['body']), at: m['created_at']),
            if (!closed)
              Align(
                alignment: Alignment.center,
                child: TextButton.icon(onPressed: _close, icon: const Icon(FluentIcons.checkmark_circle_24_regular), label: Text(tr('My issue is solved'))),
              ),
          ]);
        },
      ),
    );
  }
}

class _Bubble extends StatelessWidget {
  const _Bubble({required this.mine, required this.body, required this.at});
  final bool mine;
  final String body;
  final Object? at;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Align(
      alignment: mine ? Alignment.centerRight : Alignment.centerLeft,
      child: Container(
        constraints: BoxConstraints(maxWidth: MediaQuery.sizeOf(context).width * 0.78),
        margin: const EdgeInsets.only(bottom: 8),
        padding: const EdgeInsets.fromLTRB(12, 9, 12, 7),
        decoration: BoxDecoration(
          gradient: mine ? const LinearGradient(colors: HlBrand.cta) : null,
          color: mine ? null : t.colors.surface,
          border: mine ? null : Border.all(color: HlBrand.lavenderLine),
          borderRadius: BorderRadius.only(
            topLeft: const Radius.circular(16),
            topRight: const Radius.circular(16),
            bottomLeft: Radius.circular(mine ? 16 : 4),
            bottomRight: Radius.circular(mine ? 4 : 16),
          ),
        ),
        child: Column(crossAxisAlignment: CrossAxisAlignment.end, children: <Widget>[
          Text(body, style: TextStyle(color: mine ? Colors.white : t.colors.ink, fontSize: 14.5, height: 1.35)),
          const SizedBox(height: 2),
          Text(whenText(at), style: TextStyle(color: mine ? Colors.white70 : t.colors.muted, fontSize: 10.5)),
        ]),
      ),
    );
  }
}

// ── Refer & earn ────────────────────────────────────────────────────────────────────────────────

/// ReferScreen is Refer & earn: the person's code to share, how many joined, and a field for a
/// friend's code.
class ReferScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const ReferScreen({super.key});

  @override
  ConsumerState<ReferScreen> createState() => _ReferScreenState();
}

class _ReferScreenState extends ConsumerState<ReferScreen> {
  late Future<Map<String, dynamic>> _load = ref.read(apiProvider).get('/v1/me/referral');
  final TextEditingController _code = TextEditingController();
  bool _busy = false;

  @override
  void dispose() {
    _code.dispose();
    super.dispose();
  }

  Future<void> _claim() async {
    final String code = _code.text.trim().toUpperCase();
    if (code.isEmpty) {
      return;
    }
    setState(() => _busy = true);
    try {
      await ref.read(apiProvider).post('/v1/me/referral/claim', body: <String, dynamic>{'code': code, 'device': await installId(ref)});
      if (mounted) {
        _code.clear();
        showHlToast(context, tr('Code added. Coins arrive after your first order is delivered.'));
      }
    } catch (e) {
      if (mounted) {
        showHlToast(context, errorText(e), error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return PageFrame(
      title: tr('Refer and earn'),
      routeName: 'refer',
      body: Loaded<Map<String, dynamic>>(
        future: _load,
        onRetry: () => setState(() => _load = ref.read(apiProvider).get('/v1/me/referral')),
        builder: (BuildContext c, Map<String, dynamic> out) {
          final String code = asString(out['code']);
          final int reward = asInt(out['reward_coins_paise']);
          final String msg = tr('Get your groceries and services in minutes on HyperLocall. Use my code {code} on your first order.', {'code': code});
          return ListView(padding: const EdgeInsets.fromLTRB(16, 16, 16, 24), children: <Widget>[
            Container(
              padding: const EdgeInsets.fromLTRB(18, 16, 10, 16),
              decoration: BoxDecoration(gradient: const LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: HlBrand.header), borderRadius: BorderRadius.circular(22)),
              child: Row(children: <Widget>[
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                    Text(reward > 0 ? tr('You both get {coins} coins', {'coins': reward ~/ 100}) : tr('Invite friends'),
                        style: const TextStyle(color: Colors.white, fontSize: 20, fontWeight: FontWeight.w900, height: 1.15)),
                    const SizedBox(height: 6),
                    Text(tr('When a friend’s first order is delivered.'), style: TextStyle(color: Colors.white.withValues(alpha: 0.8), fontSize: 13)),
                  ]),
                ),
                const MascotView(pose: MascotPose.referEarn, size: 104, motion: MascotMotion.popIn),
              ]),
            ),
            const SizedBox(height: 14),
            _Card(
              child: Row(children: <Widget>[
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                    Text(tr('Your code'), style: t.type.caption),
                    Text(code, style: const TextStyle(color: ctaEnd, fontSize: 24, fontWeight: FontWeight.w900, letterSpacing: 2)),
                  ]),
                ),
                HlIconButton(
                  icon: FluentIcons.copy_24_regular,
                  label: tr('Copy'),
                  filled: false,
                  onPressed: () {
                    Clipboard.setData(ClipboardData(text: code));
                    showHlToast(context, tr('Copied.'));
                  },
                ),
              ]),
            ),
            const SizedBox(height: 10),
            PrimaryPill(label: tr('Share with friends'), icon: FluentIcons.share_24_regular, onPressed: () => shareText(context, msg)),
            const SizedBox(height: 14),
            Row(children: <Widget>[
              Expanded(child: _Stat(value: '${asInt(out['joined'])}', label: tr('Friends joined'))),
              const SizedBox(width: 10),
              Expanded(child: _Stat(value: '${asInt(out['rewarded'])}', label: tr('Rewards earned'))),
            ]),
            const SizedBox(height: 20),
            Text(tr('Have a friend’s code?'), style: t.type.heading),
            const SizedBox(height: 8),
            Row(children: <Widget>[
              Expanded(child: _Field(controller: _code, hint: tr('Enter code'), max: 16)),
              const SizedBox(width: 8),
              SecondaryButton(label: tr('Apply'), compact: true, onPressed: _busy ? null : _claim),
            ]),
            const SizedBox(height: 16),
            const SlotView(slotKey: 'slot:coins:banner'),
          ]);
        },
      ),
    );
  }
}

class _Stat extends StatelessWidget {
  const _Stat({required this.value, required this.label});
  final String value;
  final String label;

  @override
  Widget build(BuildContext context) => _Card(
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
          Text(value, style: TextStyle(color: context.hl.colors.ink, fontSize: 22, fontWeight: FontWeight.w900)),
          Text(label, style: context.hl.type.caption),
        ]),
      );
}

// ── Logged-in devices ───────────────────────────────────────────────────────────────────────────

/// DevicesScreen lists the phones signed in to this account, with sign-out for each and for all.
class DevicesScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const DevicesScreen({super.key});

  @override
  ConsumerState<DevicesScreen> createState() => _DevicesScreenState();
}

class _DevicesScreenState extends ConsumerState<DevicesScreen> {
  late Future<Map<String, dynamic>> _load = ref.read(apiProvider).get('/v1/sessions');

  Future<void> _revoke(String id) async {
    try {
      await ref.read(apiProvider).delete('/v1/sessions/${Uri.encodeComponent(id)}');
      if (mounted) {
        showHlToast(context, tr('Signed out on that device.'));
        setState(() => _load = ref.read(apiProvider).get('/v1/sessions'));
      }
    } catch (e) {
      if (mounted) {
        showHlToast(context, errorText(e), error: true);
      }
    }
  }

  Future<void> _everywhere() async {
    final bool? ok = await showHlSheet<bool>(context, builder: (BuildContext c) {
      final HlThemeData t = c.hl;
      return Padding(
        padding: const EdgeInsets.all(20),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          const Center(child: MascotView(pose: MascotPose.secureCheckout, size: 110, motion: MascotMotion.popIn)),
          Text(tr('Sign out everywhere?'), style: t.type.title, textAlign: TextAlign.center),
          const SizedBox(height: 6),
          Text(tr('Every phone, this one too, will need the OTP again.'), style: t.type.body, textAlign: TextAlign.center),
          const SizedBox(height: 16),
          PrimaryPill(label: tr('Sign out everywhere'), icon: FluentIcons.sign_out_24_regular, onPressed: () => Navigator.of(c).pop(true)),
          const SizedBox(height: 8),
          SecondaryButton(label: tr('Keep me signed in'), onPressed: () => Navigator.of(c).pop(false)),
        ]),
      );
    });
    if (ok != true || !mounted) {
      return;
    }
    try {
      await ref.read(apiProvider).post('/v1/sessions/sign-out-everywhere');
      await ref.read(servicesProvider).signOut();
      ref.invalidate(myOrdersProvider);
      if (mounted) {
        context.go('/signin');
      }
    } catch (e) {
      if (mounted) {
        showHlToast(context, errorText(e), error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return PageFrame(
      title: tr('Logged-in devices'),
      routeName: 'devices',
      bottom: SecondaryButton(label: tr('Sign out everywhere'), icon: FluentIcons.sign_out_24_regular, danger: true, onPressed: _everywhere),
      body: Loaded<Map<String, dynamic>>(
        future: _load,
        onRetry: () => setState(() => _load = ref.read(apiProvider).get('/v1/sessions')),
        builder: (BuildContext c, Map<String, dynamic> out) {
          final List<Map<String, dynamic>> list = asMapList(out['sessions']);
          return ListView(padding: const EdgeInsets.all(16), children: <Widget>[
            for (final Map<String, dynamic> s in list)
              Padding(
                padding: const EdgeInsets.only(bottom: 10),
                child: _Card(
                  child: Row(children: <Widget>[
                    Icon(asString(s['platform']) == 'ios' ? FluentIcons.phone_24_regular : FluentIcons.phone_24_regular, color: ctaEnd),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Text(asString(s['device_name'], tr('A phone')), style: t.type.label),
                        Text(asBool(s['current']) ? tr('This phone') : tr('Last used {when}', {'when': whenText(s['last_used_at'])}), style: t.type.caption),
                      ]),
                    ),
                    if (!asBool(s['current'])) SecondaryButton(label: tr('Sign out'), compact: true, onPressed: () => _revoke(asString(s['id']))),
                  ]),
                ),
              ),
          ]);
        },
      ),
    );
  }
}

// ── Alerts ──────────────────────────────────────────────────────────────────────────────────────

/// alertProvider knows which products have a price or stock alert ("productId:kind").
final FutureProvider<Set<String>> alertsProvider = FutureProvider<Set<String>>((Ref ref) async {
  final Map<String, dynamic> out = await ref.read(apiProvider).get('/v1/me/alerts');
  return asMapList(out['alerts']).map((Map<String, dynamic> a) => '${asString(a['product_id'])}:${asString(a['kind'])}').toSet();
});

/// setProductAlert turns a product's price-drop ("price") or back-in-stock ("stock") alert on or off.
Future<void> setProductAlert(WidgetRef ref, BuildContext context, String productId, String kind, bool on) async {
  final Place? p = ref.read(placeProvider);
  try {
    if (on) {
      final String q = p == null ? '' : '&lat=${p.lat}&lng=${p.lng}';
      await ref.read(apiProvider).put('/v1/me/alerts/${Uri.encodeComponent(productId)}?kind=$kind$q');
    } else {
      await ref.read(apiProvider).delete('/v1/me/alerts/${Uri.encodeComponent(productId)}');
    }
    ref.invalidate(alertsProvider);
    if (context.mounted) {
      showHlToast(context, on ? (kind == 'stock' ? tr('We will tell you when it is back.') : tr('We will tell you when the price drops.')) : tr('Alert removed.'));
    }
  } catch (e) {
    if (context.mounted) {
      showHlToast(context, errorText(e), error: true);
    }
  }
}

/// AlertButton is the bell on a product page: price drop when in stock, "notify me" when not.
class AlertButton extends ConsumerWidget {
  /// Creates the button.
  const AlertButton({super.key, required this.productId, required this.inStock});

  /// productId is the product.
  final String productId;

  /// inStock picks the alert kind.
  final bool inStock;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final String kind = inStock ? 'price' : 'stock';
    final bool on = ref.watch(alertsProvider).value?.contains('$productId:$kind') ?? false;
    final String label = inStock ? tr('Price drop alert') : tr('Notify me when back');
    return Pressable(
      onTap: () => setProductAlert(ref, context, productId, kind, !on),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
        decoration: BoxDecoration(
          color: on ? HlBrand.lavender : context.hl.colors.surface,
          borderRadius: BorderRadius.circular(999),
          border: Border.all(color: on ? ctaEnd : HlBrand.lavenderLine),
        ),
        child: Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
          Icon(on ? FluentIcons.alert_on_24_filled : FluentIcons.alert_24_regular, size: 16, color: ctaEnd),
          const SizedBox(width: 6),
          Text(label, style: const TextStyle(color: ctaEnd, fontWeight: FontWeight.w800, fontSize: 12.5)),
        ]),
      ),
    );
  }
}

/// AlertsScreen lists the person's price and stock alerts.
class AlertsScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const AlertsScreen({super.key});

  @override
  ConsumerState<AlertsScreen> createState() => _AlertsScreenState();
}

class _AlertsScreenState extends ConsumerState<AlertsScreen> {
  late Future<Map<String, dynamic>> _load = ref.read(apiProvider).get('/v1/me/alerts');

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return PageFrame(
      title: tr('Price and stock alerts'),
      routeName: 'alerts',
      body: Loaded<Map<String, dynamic>>(
        future: _load,
        onRetry: () => setState(() => _load = ref.read(apiProvider).get('/v1/me/alerts')),
        builder: (BuildContext c, Map<String, dynamic> out) {
          final List<Map<String, dynamic>> list = asMapList(out['alerts']);
          if (list.isEmpty) {
            return _Empty(pose: MascotPose.priceDrop, title: tr('No alerts yet.'), body: tr('Tap the bell on any product to hear when its price drops or it is back in stock.'));
          }
          return ListView(padding: const EdgeInsets.all(16), children: <Widget>[
            for (final Map<String, dynamic> a in list)
              Padding(
                padding: const EdgeInsets.only(bottom: 10),
                child: _Card(
                  onTap: () => context.push('/product/${asString(a['product_id'])}'),
                  child: Row(children: <Widget>[
                    Icon(asString(a['kind']) == 'stock' ? FluentIcons.box_24_regular : FluentIcons.arrow_trending_down_24_regular, color: ctaEnd),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Text(asString(a['name']), style: t.type.label),
                        Text(
                          asString(a['kind']) == 'stock'
                              ? tr('When it is back in stock')
                              : (a['price_paise'] is num ? tr('When it drops below {price}', {'price': formatRupees(asInt(a['price_paise']))}) : tr('When the price drops')),
                          style: t.type.caption,
                        ),
                      ]),
                    ),
                    HlIconButton(
                      icon: FluentIcons.delete_24_regular,
                      label: tr('Remove'),
                      filled: false,
                      onPressed: () async {
                        await setProductAlert(ref, context, asString(a['product_id']), asString(a['kind']), false);
                        setState(() => _load = ref.read(apiProvider).get('/v1/me/alerts'));
                      },
                    ),
                  ]),
                ),
              ),
          ]);
        },
      ),
    );
  }
}

// ── SOS contacts ────────────────────────────────────────────────────────────────────────────────

/// SafetyScreen sets the two people told when the person presses SOS.
class SafetyScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const SafetyScreen({super.key});

  @override
  ConsumerState<SafetyScreen> createState() => _SafetyScreenState();
}

class _SafetyScreenState extends ConsumerState<SafetyScreen> {
  final List<(TextEditingController, TextEditingController)> _rows = <(TextEditingController, TextEditingController)>[
    (TextEditingController(), TextEditingController()),
    (TextEditingController(), TextEditingController()),
  ];
  late final Future<void> _load = _fetch();
  bool _busy = false;

  Future<void> _fetch() async {
    final Map<String, dynamic> out = await ref.read(apiProvider).get('/v1/me/safety-contacts');
    final List<Map<String, dynamic>> list = asMapList(out['contacts']);
    for (int i = 0; i < list.length && i < 2; i++) {
      _rows[i].$1.text = asString(list[i]['name']);
      _rows[i].$2.text = asString(list[i]['phone']);
    }
  }

  @override
  void dispose() {
    for (final (TextEditingController a, TextEditingController b) in _rows) {
      a.dispose();
      b.dispose();
    }
    super.dispose();
  }

  Future<void> _save() async {
    setState(() => _busy = true);
    try {
      await ref.read(apiProvider).put('/v1/me/safety-contacts', body: <String, dynamic>{
        'contacts': <Map<String, String>>[
          for (final (TextEditingController n, TextEditingController p) in _rows)
            if (p.text.trim().isNotEmpty) <String, String>{'name': n.text.trim(), 'phone': p.text.trim()},
        ],
      });
      if (mounted) {
        showHlToast(context, tr('Saved.'));
      }
    } catch (e) {
      if (mounted) {
        showHlToast(context, errorText(e), error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return PageFrame(
      title: tr('SOS contacts'),
      routeName: 'safety',
      bottom: PrimaryPill(label: tr('Save'), icon: FluentIcons.checkmark_24_regular, phase: _busy ? ButtonPhase.loading : ButtonPhase.idle, onPressed: _busy ? null : _save),
      body: FutureBuilder<void>(
        future: _load,
        builder: (BuildContext c, AsyncSnapshot<void> snap) => ListView(padding: const EdgeInsets.all(16), children: <Widget>[
          Text(tr('When you press SOS during an order or a ride, we alert our safety team and these two people with your location.'), style: t.type.body),
          const SizedBox(height: 16),
          for (int i = 0; i < _rows.length; i++) ...<Widget>[
            Text(tr('Contact {n}', {'n': i + 1}), style: t.type.label),
            const SizedBox(height: 6),
            _Field(controller: _rows[i].$1, hint: tr('Name'), max: 60),
            const SizedBox(height: 8),
            _Field(controller: _rows[i].$2, hint: tr('Phone number'), keyboard: TextInputType.phone, max: 15),
            const SizedBox(height: 16),
          ],
        ]),
      ),
    );
  }
}

/// raiseSos asks for help during [orderId]: it alerts the safety team (with the phone's location
/// when allowed) and then offers the emergency number.
Future<void> raiseSos(BuildContext context, WidgetRef ref, String orderId, {double? lat, double? lng}) async {
  final bool? go = await showHlSheet<bool>(context, builder: (BuildContext c) {
    final HlThemeData t = c.hl;
    return Padding(
      padding: const EdgeInsets.all(20),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Need help right now?'), style: t.type.title, textAlign: TextAlign.center),
        const SizedBox(height: 6),
        Text(tr('We alert our safety team and your SOS contacts with your location.'), style: t.type.body, textAlign: TextAlign.center),
        const SizedBox(height: 16),
        Pressable(
          onTap: () => Navigator.of(c).pop(true),
          child: Container(
            height: 56,
            alignment: Alignment.center,
            decoration: BoxDecoration(color: t.colors.danger, borderRadius: BorderRadius.circular(16)),
            child: Text(tr('SEND SOS'), style: const TextStyle(color: Colors.white, fontWeight: FontWeight.w900, fontSize: 17, letterSpacing: 0.6)),
          ),
        ),
        const SizedBox(height: 8),
        SecondaryButton(label: tr('Not now'), onPressed: () => Navigator.of(c).pop(false)),
      ]),
    );
  });
  if (go != true) {
    return;
  }
  try {
    final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/sos', idempotencyKey: newId(), body: <String, dynamic>{
      'order_id': orderId,
      'lat': ?lat,
      'lng': ?lng,
    });
    final String number = asString(out['emergency_number'], '112');
    if (context.mounted) {
      showHlToast(context, tr('Help is on the way. Our team will call you.'));
      await openExternal('tel:$number');
    }
  } catch (e) {
    if (context.mounted) {
      showHlToast(context, errorText(e), error: true);
      await openExternal('tel:112');
    }
  }
}

// ── Offers near you ─────────────────────────────────────────────────────────────────────────────

/// OffersNearScreen is every live deal near the customer: running sales, then stores, brands and
/// categories with deals. The Studio offers slot sits on top.
class OffersNearScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const OffersNearScreen({super.key});

  @override
  ConsumerState<OffersNearScreen> createState() => _OffersNearScreenState();
}

class _OffersNearScreenState extends ConsumerState<OffersNearScreen> {
  late Future<Map<String, dynamic>> _load = _fetch();

  Future<Map<String, dynamic>> _fetch() {
    final Place? p = ref.read(placeProvider);
    return ref.read(apiProvider).get('/v1/offers/zone', query: p == null ? null : <String, Object?>{'lat': p.lat, 'lng': p.lng});
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return PageFrame(
      title: tr('Offers near you'),
      routeName: 'offers',
      body: Loaded<Map<String, dynamic>>(
        future: _load,
        onRetry: () => setState(() => _load = _fetch()),
        builder: (BuildContext c, Map<String, dynamic> out) {
          final List<Map<String, dynamic>> deals = asMapList(out['deals']);
          Widget group(String title, String key, String Function(Map<String, dynamic>) link) {
            final List<Map<String, dynamic>> list = asMapList(out[key]);
            if (list.isEmpty) {
              return const SizedBox.shrink();
            }
            return Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              const SizedBox(height: 16),
              Text(title, style: t.type.heading),
              const SizedBox(height: 8),
              SizedBox(
                height: 92,
                child: ListView.separated(
                  scrollDirection: Axis.horizontal,
                  itemCount: list.length,
                  separatorBuilder: (_, _) => const SizedBox(width: 10),
                  itemBuilder: (_, int i) => SizedBox(
                    width: 150,
                    child: _Card(
                      onTap: () => context.push(link(list[i])),
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Text(asString(list[i]['name']), maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.label),
                        const Spacer(),
                        Text(tr('Up to {pct}% off', {'pct': (asInt(list[i]['best_discount_bp']) / 100).round()}),
                            style: const TextStyle(color: HlBrand.saveGreen, fontWeight: FontWeight.w900)),
                        Text(tr('{count} deals', {'count': asInt(list[i]['deals'])}), style: t.type.caption),
                      ]),
                    ),
                  ),
                ),
              ),
            ]);
          }

          if (deals.isEmpty && asMapList(out['stores']).isEmpty) {
            return ListView(children: <Widget>[
              const SlotView(slotKey: 'slot:offers:top_banner'),
              _Empty(pose: MascotPose.offersCoupons, title: tr('No offers near you right now.'), body: tr('New deals start every day. Check back soon.')),
            ]);
          }
          return ListView(padding: const EdgeInsets.fromLTRB(16, 12, 16, 24), children: <Widget>[
            const SlotView(slotKey: 'slot:offers:top_banner'),
            if (deals.isNotEmpty) ...<Widget>[
              Text(tr('Live now'), style: t.type.heading),
              const SizedBox(height: 8),
              for (final Map<String, dynamic> d in deals)
                Padding(
                  padding: const EdgeInsets.only(bottom: 8),
                  child: _Card(
                    child: Row(children: <Widget>[
                      Icon(FluentIcons.flash_24_filled, color: HlBrand.flash.first),
                      const SizedBox(width: 10),
                      Expanded(
                        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                          Text(asString(d['title']), style: t.type.label),
                          Text(tr('{count} items · ends {when}', {'count': asInt(d['items']), 'when': whenText(d['ends_at'])}), style: t.type.caption),
                        ]),
                      ),
                    ]),
                  ),
                ),
            ],
            group(tr('Stores with deals'), 'stores', (Map<String, dynamic> s) => '/store/${asString(s['id'])}'),
            group(tr('Brands on offer'), 'brands', (Map<String, dynamic> b) => '/search?q=${Uri.encodeComponent(asString(b['name']))}'),
            group(tr('Categories on offer'), 'categories', (Map<String, dynamic> k) => '/category/${asString(k['id'])}'),
          ]);
        },
      ),
    );
  }
}

// ── Tag page ────────────────────────────────────────────────────────────────────────────────────

/// TagScreen is a tag's landing page (#monsoon, #diwali…): its products as a 3-column grid.
class TagScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const TagScreen({super.key, required this.slug});

  /// slug is the tag.
  final String slug;

  @override
  ConsumerState<TagScreen> createState() => _TagScreenState();
}

class _TagScreenState extends ConsumerState<TagScreen> {
  late Future<Map<String, dynamic>> _load = _fetch();

  Future<Map<String, dynamic>> _fetch() {
    Telemetry.instance.event('view', 'tag', widget.slug, slot: 'tag');
    final Place? p = ref.read(placeProvider);
    return ref.read(apiProvider).get('/v1/tags/${Uri.encodeComponent(widget.slug)}', query: p == null ? null : <String, Object?>{'lat': p.lat, 'lng': p.lng});
  }

  @override
  Widget build(BuildContext context) {
    return Loaded<Map<String, dynamic>>(
      future: _load,
      onRetry: () => setState(() => _load = _fetch()),
      builder: (BuildContext c, Map<String, dynamic> out) {
        final Map<String, dynamic> tag = asMap(out['tag']);
        final String label = asString(tag['label_$langCode'], asString(tag['label_en'], asString(tag['label'], widget.slug)));
        final List<ProductCard> cards = asMapList(out['products']).map(ProductCard.fromJson).toList();
        return PageFrame(
          title: '#$label',
          routeName: 'tag',
          body: cards.isEmpty
              ? _Empty(pose: MascotPose.noSearchResults, title: tr('Nothing here near you yet.'))
              : SduiScope(
                  child: GridView.builder(
                    padding: const EdgeInsets.fromLTRB(12, 14, 12, 24),
                    gridDelegate: const SliverGridDelegateWithFixedCrossAxisCount(crossAxisCount: 3, mainAxisSpacing: 10, crossAxisSpacing: 8, childAspectRatio: 0.5),
                    itemCount: cards.length,
                    itemBuilder: (_, int i) => ProductTile(card: cards[i], variant: 'zepto_compact'),
                  ),
                ),
        );
      },
    );
  }
}

// ── Rider dues ──────────────────────────────────────────────────────────────────────────────────

/// RiderDuesScreen lists what the person still owes a rider directly (an at-door fee paid by UPI),
/// with the rider's UPI ID to pay.
class RiderDuesScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const RiderDuesScreen({super.key});

  @override
  ConsumerState<RiderDuesScreen> createState() => _RiderDuesScreenState();
}

class _RiderDuesScreenState extends ConsumerState<RiderDuesScreen> {
  late Future<Map<String, dynamic>> _load = ref.read(apiProvider).get('/v1/me/pilot-dues');

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return PageFrame(
      title: tr('Pay your rider'),
      routeName: 'rider_dues',
      body: Loaded<Map<String, dynamic>>(
        future: _load,
        onRetry: () => setState(() => _load = ref.read(apiProvider).get('/v1/me/pilot-dues')),
        builder: (BuildContext c, Map<String, dynamic> out) {
          final List<Map<String, dynamic>> list = asMapList(out['dues']);
          if (list.isEmpty) {
            return _Empty(pose: MascotPose.paymentSuccessful, title: tr('Nothing to pay.'));
          }
          return ListView(padding: const EdgeInsets.all(16), children: <Widget>[
            for (final Map<String, dynamic> d in list)
              Padding(
                padding: const EdgeInsets.only(bottom: 10),
                child: _Card(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                    Row(children: <Widget>[
                      Expanded(child: Text(asString(d['pilot_name'], tr('Your rider')), style: t.type.label)),
                      Text(formatRupees(asInt(d['amount_paise'])), style: t.type.label),
                    ]),
                    Text(riderDueWords(asString(d['reason'])), style: t.type.caption),
                    if (asString(d['status']) == 'owed' && asString(d['pilot_upi_id']).isNotEmpty) ...<Widget>[
                      const SizedBox(height: 10),
                      PrimaryPill(
                        label: tr('Pay {amount} by UPI', {'amount': formatRupees(asInt(d['amount_paise']))}),
                        icon: FluentIcons.payment_24_regular,
                        onPressed: () => openExternal(
                            'upi://pay?pa=${Uri.encodeComponent(asString(d['pilot_upi_id']))}&pn=${Uri.encodeComponent(asString(d['pilot_name'], 'Rider'))}&am=${(asInt(d['amount_paise']) / 100).toStringAsFixed(2)}&cu=INR'),
                      ),
                    ] else
                      Padding(padding: const EdgeInsets.only(top: 6), child: StatusPill(text: asString(d['status']) == 'owed' ? tr('Pay in cash') : tr('Settled'), colour: t.colors.muted)),
                  ]),
                ),
              ),
          ]);
        },
      ),
    );
  }
}

// ── Shared trip ─────────────────────────────────────────────────────────────────────────────────

/// SharedTripScreen shows a trip someone shared with this person (status only; no sign-in needed).
class SharedTripScreen extends ConsumerWidget {
  /// Creates the page.
  const SharedTripScreen({super.key, required this.token});

  /// token is the share link's token.
  final String token;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    return PageFrame(
      title: tr('Shared trip'),
      routeName: 'shared',
      body: Loaded<Map<String, dynamic>>(
        future: ref.read(apiProvider).get('/v1/share/${Uri.encodeComponent(token)}', signedIn: false),
        onRetry: () {},
        builder: (BuildContext c, Map<String, dynamic> out) => ListView(padding: const EdgeInsets.all(16), children: <Widget>[
          const Center(child: MascotView(pose: MascotPose.liveTracking, size: 150, motion: MascotMotion.popIn)),
          const SizedBox(height: 10),
          Text(statusWords(asString(out['status'])), textAlign: TextAlign.center, style: t.type.title),
          if (out['eta_minutes'] is num)
            Text(tr('About {min} min away', {'min': asInt(out['eta_minutes'])}), textAlign: TextAlign.center, style: t.type.body),
          if (asString(out['pilot_name']).isNotEmpty) Text(asString(out['pilot_name']), textAlign: TextAlign.center, style: t.type.caption),
        ]),
      ),
    );
  }
}

// ── Not here yet ────────────────────────────────────────────────────────────────────────────────

/// WaitlistCard is shown where nothing is served yet: the cities we serve today and a one-tap
/// "tell me when you launch here" (only the ~1 km area is kept, never the exact point).
class WaitlistCard extends ConsumerStatefulWidget {
  /// Creates the card.
  const WaitlistCard({super.key});

  @override
  ConsumerState<WaitlistCard> createState() => _WaitlistCardState();
}

class _WaitlistCardState extends ConsumerState<WaitlistCard> {
  late final Future<Map<String, dynamic>> _cities = ref.read(apiProvider).get('/v1/cities', signedIn: false).catchError((Object _) => <String, dynamic>{});
  bool _joined = false;
  bool _busy = false;

  Future<void> _join() async {
    final Place? p = ref.read(placeProvider);
    if (p == null) {
      context.push('/location');
      return;
    }
    setState(() => _busy = true);
    try {
      await ref.read(apiProvider).post('/v1/waitlist', body: <String, dynamic>{'device': await installId(ref), 'lat': p.lat, 'lng': p.lng});
      if (mounted) {
        setState(() => _joined = true);
      }
    } catch (e) {
      if (mounted) {
        showHlToast(context, errorText(e), error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Padding(
      padding: const EdgeInsets.fromLTRB(20, 28, 20, 20),
      child: Column(children: <Widget>[
        const MascotView(pose: MascotPose.storeClosed, size: 150, motion: MascotMotion.popIn),
        const SizedBox(height: 10),
        Text(tr('We are not in your area yet'), textAlign: TextAlign.center, style: t.type.title),
        const SizedBox(height: 6),
        Text(tr('Shops near you will show up here as soon as they join.'), textAlign: TextAlign.center, style: t.type.body.copyWith(color: t.colors.ink2)),
        const SizedBox(height: 16),
        if (_joined)
          StatusPill(text: tr('We will tell you when we launch here'), colour: t.colors.success)
        else
          PrimaryPill(
            label: tr('Notify me when you launch'),
            icon: FluentIcons.alert_24_regular,
            phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
            onPressed: _busy ? null : _join,
          ),
        const SizedBox(height: 10),
        SecondaryButton(label: tr('Try another address'), icon: FluentIcons.location_24_regular, onPressed: () => context.push('/location')),
        FutureBuilder<Map<String, dynamic>>(
          future: _cities,
          builder: (BuildContext _, AsyncSnapshot<Map<String, dynamic>> snap) {
            final List<Map<String, dynamic>> list = asMapList(snap.data?['cities']);
            if (list.isEmpty) {
              return const SizedBox.shrink();
            }
            return Padding(
              padding: const EdgeInsets.only(top: 18),
              child: Column(children: <Widget>[
                Text(tr('We deliver in'), style: t.type.caption),
                const SizedBox(height: 6),
                Wrap(spacing: 6, runSpacing: 6, alignment: WrapAlignment.center, children: <Widget>[
                  for (final Map<String, dynamic> c in list)
                    Chip(label: Text(asString(c['name'])), backgroundColor: HlBrand.lavender, side: BorderSide.none, labelStyle: const TextStyle(color: ctaEnd, fontWeight: FontWeight.w700)),
                ]),
              ]),
            );
          },
        ),
      ]),
    );
  }
}

// ── Society cart ────────────────────────────────────────────────────────────────────────────────

/// openSocietyCart starts a shared cart for [storeId] at the person's current address, closing at
/// the chosen time, and opens it.
Future<void> openSocietyCart(BuildContext context, WidgetRef ref, String storeId) async {
  final Place? place = ref.read(placeProvider);
  if (place?.addressId == null) {
    showHlToast(context, tr('Pick a saved address first.'), error: true);
    return;
  }
  final DateTime now = DateTime.now();
  final DateTime? closes = await showHlSheet<DateTime>(context, builder: (BuildContext c) {
    final HlThemeData t = c.hl;
    DateTime at(int h) => now.add(Duration(hours: h));
    final DateTime morning = DateTime(now.year, now.month, now.day + 1, 8);
    return Padding(
      padding: const EdgeInsets.all(20),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        const Center(child: MascotView(pose: MascotPose.community, size: 110, motion: MascotMotion.popIn)),
        Text(tr('Order with your society'), style: t.type.title, textAlign: TextAlign.center),
        const SizedBox(height: 6),
        Text(tr('Neighbours join with your code and add their own items. At closing time each gets their own order, delivered together, and the delivery fee is split.'),
            style: t.type.body, textAlign: TextAlign.center),
        const SizedBox(height: 14),
        Text(tr('Close the cart'), style: t.type.label),
        const SizedBox(height: 6),
        SecondaryButton(label: tr('In 2 hours'), onPressed: () => Navigator.of(c).pop(at(2))),
        const SizedBox(height: 6),
        SecondaryButton(label: tr('In 6 hours'), onPressed: () => Navigator.of(c).pop(at(6))),
        const SizedBox(height: 6),
        SecondaryButton(label: tr('Tomorrow 8 AM'), onPressed: () => Navigator.of(c).pop(morning)),
      ]),
    );
  });
  if (closes == null || !context.mounted) {
    return;
  }
  try {
    final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/society-carts', body: <String, dynamic>{
      'store_id': storeId,
      'closes_at': closes.toUtc().toIso8601String(),
      'address_id': place!.addressId,
    });
    final String code = asString(out['code']);
    await _addMine(ref, code, storeId);
    if (context.mounted) {
      context.push('/society/$code');
    }
  } catch (e) {
    if (context.mounted) {
      showHlToast(context, errorText(e), error: true);
    }
  }
}

/// _addMine puts the person's cart lines from [storeId] into the society cart [code].
Future<int> _addMine(WidgetRef ref, String code, String storeId) async {
  final List<BasketLine> mine = ref.read(basketProvider).where((BasketLine l) => l.storeId == storeId && !l.isPrint).toList();
  if (mine.isEmpty) {
    return 0;
  }
  await ref.read(apiProvider).post('/v1/society-carts/${Uri.encodeComponent(code)}/lines', body: <String, dynamic>{
    'items': <Map<String, dynamic>>[for (final BasketLine l in mine) <String, dynamic>{'offer_id': l.offerId, 'qty': l.qty}],
  });
  ref.read(basketProvider.notifier).clearStore(storeId);
  return mine.length;
}

/// joinSocietyCart asks for a neighbour's code and opens their cart.
Future<void> joinSocietyCart(BuildContext context) async {
  final TextEditingController code = TextEditingController();
  final String? got = await showHlSheet<String>(context, builder: (BuildContext c) {
    final HlThemeData t = c.hl;
    return Padding(
      padding: EdgeInsets.fromLTRB(20, 20, 20, 20 + MediaQuery.viewInsetsOf(c).bottom),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Join a society cart'), style: t.type.title),
        const SizedBox(height: 10),
        _Field(controller: code, hint: tr('Code from your neighbour'), max: 16),
        const SizedBox(height: 12),
        PrimaryPill(label: tr('Join'), onPressed: () => Navigator.of(c).pop(code.text.trim().toUpperCase())),
      ]),
    );
  });
  code.dispose();
  if (got != null && got.isNotEmpty && context.mounted) {
    context.push('/society/${Uri.encodeComponent(got)}');
  }
}

/// SocietyScreen is one society cart: who joined, what each added (first names only), the closing
/// time, and adding this person's own cart items.
class SocietyScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const SocietyScreen({super.key, required this.code});

  /// code is the share code.
  final String code;

  @override
  ConsumerState<SocietyScreen> createState() => _SocietyScreenState();
}

class _SocietyScreenState extends ConsumerState<SocietyScreen> {
  late Future<Map<String, dynamic>> _load = _fetch();
  Future<Map<String, dynamic>> _fetch() => ref.read(apiProvider).get('/v1/society-carts/${Uri.encodeComponent(widget.code)}');

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return PageFrame(
      title: tr('Society cart'),
      routeName: 'society',
      body: Loaded<Map<String, dynamic>>(
        future: _load,
        onRetry: () => setState(() => _load = _fetch()),
        builder: (BuildContext c, Map<String, dynamic> cart) {
          final bool open = asString(cart['status']) == 'open';
          final String storeId = asString(cart['store_id']);
          final int mine = ref.watch(basketProvider).where((BasketLine l) => l.storeId == storeId && !l.isPrint).length;
          return ListView(padding: const EdgeInsets.all(16), children: <Widget>[
            _Card(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(asString(cart['store_name']), style: t.type.title),
                Text(tr('{people} neighbours · closes {when}', {'people': asInt(cart['people']), 'when': whenText(cart['closes_at'])}), style: t.type.caption),
                if (asString(cart['area']).isNotEmpty) Text(asString(cart['area']), style: t.type.caption),
                const SizedBox(height: 10),
                Row(children: <Widget>[
                  Text(widget.code, style: const TextStyle(color: ctaEnd, fontSize: 22, fontWeight: FontWeight.w900, letterSpacing: 2)),
                  const Spacer(),
                  SecondaryButton(
                    label: tr('Invite'),
                    icon: FluentIcons.share_24_regular,
                    compact: true,
                    onPressed: () => shareText(context, tr('Join our society order from {store} on HyperLocall. Code: {code}', {'store': asString(cart['store_name']), 'code': widget.code})),
                  ),
                ]),
              ]),
            ),
            const SizedBox(height: 14),
            if (open)
              PrimaryPill(
                label: mine == 0 ? tr('Shop at this store') : tr('Add my {n} cart items', {'n': mine}),
                icon: mine == 0 ? FluentIcons.store_microsoft_24_regular : FluentIcons.add_24_regular,
                onPressed: () async {
                  if (mine == 0) {
                    context.push('/store/$storeId');
                    return;
                  }
                  try {
                    await _addMine(ref, widget.code, storeId);
                    setState(() => _load = _fetch());
                  } catch (e) {
                    if (context.mounted) {
                      showHlToast(context, errorText(e), error: true);
                    }
                  }
                },
              )
            else if (asString(cart['order_id']).isNotEmpty)
              SecondaryButton(label: tr('See my order'), onPressed: () => context.push('/order/${asString(cart['order_id'])}')),
            const SizedBox(height: 14),
            Text(tr('In the cart'), style: t.type.heading),
            for (final Map<String, dynamic> l in asMapList(cart['lines']))
              ListTile(
                contentPadding: EdgeInsets.zero,
                leading: CircleAvatar(backgroundColor: HlBrand.lavender, child: Text(asString(l['name'], '?').characters.first, style: const TextStyle(color: ctaEnd))),
                title: Text('${asInt(l['qty'])} × ${asString(l['product'])}', style: t.type.label),
                subtitle: Text(asBool(l['mine']) ? tr('You') : asString(l['name']), style: t.type.caption),
              ),
          ]);
        },
      ),
    );
  }
}
