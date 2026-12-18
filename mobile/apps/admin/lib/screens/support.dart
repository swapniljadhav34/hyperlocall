// Support: customer, shop and pilot tickets (read the conversation, reply in their language with a
// canned answer or an internal note, set the status), canned replies, privacy requests (export,
// delete, correct), the owners' inbox and app crash reports.

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../ui.dart';
import 'resource.dart';

/// ticketStatuses name the ticket states.
const Map<String, String> ticketStatuses = <String, String>{'open': 'Open', 'waiting_customer': 'Waiting for them', 'resolved': 'Resolved', 'closed': 'Closed'};

/// SupportHub is the support place.
class SupportHub extends StatelessWidget {
  /// Creates the hub.
  const SupportHub({super.key, required this.session, required this.search});

  /// session is who is signed in.
  final Session session;

  /// search is the top-bar text.
  final ValueNotifier<String> search;

  @override
  Widget build(BuildContext context) {
    final Session s = session;
    return HubPage(
      tabs: <(String, Widget)>[
        (
          'Tickets',
          ResourcePage(
            session: s,
            search: search,
            title: 'Tickets',
            subtitle: 'Open a ticket to read it and reply. Grievances have a legal reply deadline.',
            path: '/v1/admin/support/tickets',
            listKey: 'tickets',
            filters: const <Filter>[
              Filter('status', 'Status', <String, String>{'': 'All', ...ticketStatuses}, initial: 'open'),
              Filter('grievance', 'Grievance', <String, String>{'': 'Any', 'true': 'Grievances only'}),
            ],
            onOpen: (BuildContext c, Map<String, dynamic> r) => showDialog<bool>(
              context: c,
              builder: (_) => TicketDetail(session: s, id: asString(r['id'])),
            ),
          ),
        ),
        (
          'Canned replies',
          ResourcePage(
            session: s,
            search: search,
            title: 'Canned replies',
            subtitle: 'Ready answers in English, Hindi and Marathi to reply faster.',
            path: '/v1/admin/support/canned',
            listKey: 'canned',
            headerActions: <HeaderAction>[
              if (s.canSupport)
                HeaderAction('New reply', (BuildContext c) async {
                  final Map<String, dynamic>? v = await askForm(
                    c,
                    title: 'New canned reply',
                    confirm: 'Save',
                    fields: const <Field>[
                      Field('title', 'Title', example: 'Order is late', required: true),
                      Field('body_en', 'English', example: 'Sorry for the wait. Your order is on its way.', kind: FieldKind.multiline, required: true),
                      Field('body_hi', 'Hindi', example: 'देर के लिए माफ़ी। आपका ऑर्डर रास्ते में है।', kind: FieldKind.multiline, required: true),
                      Field('body_mr', 'Marathi', example: 'उशिराबद्दल क्षमस्व. तुमची ऑर्डर वाटेत आहे.', kind: FieldKind.multiline, required: true),
                    ],
                  );
                  if (v == null || !c.mounted) {
                    return false;
                  }
                  return act(c, () => s.api.post('/v1/admin/support/canned', body: v), done: 'Saved.');
                }, primary: true),
            ],
          ),
        ),
        (
          'Privacy requests',
          ResourcePage(
            session: s,
            search: search,
            title: 'Privacy requests',
            subtitle: 'People asking for a copy of their data, to delete it, or to correct it. The server runs exports and deletions; this is the record.',
            path: '/v1/admin/data-requests',
            listKey: 'requests',
            onOpen: (BuildContext c, Map<String, dynamic> r) => showRecord(c, title: 'Privacy request', row: r),
          ),
        ),
        (
          'Inbox',
          ResourcePage(
            session: s,
            search: search,
            title: 'Inbox',
            subtitle: 'Alerts for the owners: incidents, money mismatches and other things to look at.',
            path: '/v1/admin/inbox',
            listKey: 'items',
            actions: <RowAction>[
              RowAction(
                'Mark read',
                (BuildContext c, Map<String, dynamic> r) => act(c, () => s.api.post('/v1/admin/inbox/${asString(r['id'])}/read'), done: 'Marked read.'),
                icon: FluentIcons.mail_read_24_regular,
                when: (Map<String, dynamic> r) => r['read_at'] == null,
              ),
            ],
            onOpen: (BuildContext c, Map<String, dynamic> r) => showRecord(c, title: asString(r['title'], 'Inbox'), row: r),
          ),
        ),
        (
          'App crashes',
          ResourcePage(
            session: s,
            search: search,
            title: 'App crashes',
            subtitle: 'Crash reports the apps sent, grouped by where they happened.',
            path: '/v1/admin/crashes',
            listKey: 'crashes',
            onOpen: (BuildContext c, Map<String, dynamic> r) => showRecord(c, title: 'Crash', row: r),
          ),
        ),
      ],
    );
  }
}

/// TicketDetail shows a ticket's conversation and lets support reply and set the status.
class TicketDetail extends StatefulWidget {
  /// Creates the detail for ticket [id].
  const TicketDetail({super.key, required this.session, required this.id});

  /// session is who is signed in.
  final Session session;

  /// id is the ticket.
  final String id;

  @override
  State<TicketDetail> createState() => _TicketDetailState();
}

class _TicketDetailState extends State<TicketDetail> {
  late Future<Map<String, dynamic>> _load = _fetch();

  /// _reply is the message being written.
  final TextEditingController _reply = TextEditingController();

  /// _internal makes the reply a note only staff see.
  bool _internal = false;

  /// _busy is true while sending.
  bool _busy = false;

  /// _changed reloads the list on close.
  bool _changed = false;

  /// _canned are the ready answers.
  List<Map<String, dynamic>> _canned = <Map<String, dynamic>>[];

  Future<Map<String, dynamic>> _fetch() async {
    final Map<String, dynamic> a = await widget.session.api.get('/v1/admin/support/tickets/${widget.id}');
    if (_canned.isEmpty) {
      try {
        _canned = asMapList((await widget.session.api.get('/v1/admin/support/canned'))['canned']);
      } on Object {
        // Canned replies are a help, not needed to answer.
      }
    }
    return a;
  }

  @override
  void dispose() {
    _reply.dispose();
    super.dispose();
  }

  Future<void> _send() async {
    final String body = _reply.text.trim();
    if (body.isEmpty) {
      return;
    }
    setState(() => _busy = true);
    final bool ok = await act(
      context,
      () => widget.session.api.post('/v1/admin/support/tickets/${widget.id}/reply', body: <String, dynamic>{'body': body, 'internal': _internal}),
      done: _internal ? 'Note added.' : 'Reply sent.',
    );
    if (mounted) {
      setState(() {
        _busy = false;
        if (ok) {
          _reply.clear();
          _changed = true;
          _load = _fetch();
        }
      });
    }
  }

  Future<void> _status(String status) async {
    if (await act(context, () => widget.session.api.post('/v1/admin/support/tickets/${widget.id}/status', body: <String, dynamic>{'status': status}), done: 'Status: ${ticketStatuses[status]}.') &&
        mounted) {
      setState(() {
        _changed = true;
        _load = _fetch();
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Dialog(
      insetPadding: EdgeInsets.all(hl.space.xl),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 820, maxHeight: 820),
        child: FutureBuilder<Map<String, dynamic>>(
          future: _load,
          builder: (BuildContext context, AsyncSnapshot<Map<String, dynamic>> snap) {
            if (snap.hasError) {
              return Padding(
                padding: EdgeInsets.all(hl.space.xl),
                child: ErrorPanel(
                  error: snap.error!,
                  onRetry: () => setState(() {
                    _load = _fetch();
                  }),
                ),
              );
            }
            if (!snap.hasData) {
              return const SizedBox(height: 240, child: Center(child: CircularProgressIndicator()));
            }
            final Map<String, dynamic> t = asMap(snap.data!['ticket']);
            final List<Map<String, dynamic>> msgs = asMapList(snap.data!['messages']);
            final String status = asString(t['status']);
            return Padding(
              padding: EdgeInsets.all(hl.space.xl),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: <Widget>[
                  Row(
                    children: <Widget>[
                      Expanded(child: Text('${asString(t['code'])} · ${asString(t['subject'], words(asString(t['category'])))}', style: hl.type.heading)),
                      StatusText(status),
                      IconButton(onPressed: () => Navigator.of(context).pop(_changed), icon: const Icon(FluentIcons.dismiss_24_regular)),
                    ],
                  ),
                  Text(
                    '${words(asString(t['app']))} app · ${words(asString(t['category']))}${asString(t['order_id']).isEmpty ? '' : ' · order ${asString(t['order_id'])}'}${asBool(t['is_grievance']) ? ' · grievance, reply by ${formatWhen(t['resolve_due_at'])}' : ''}',
                    style: hl.type.body.copyWith(color: hl.colors.ink2),
                  ),
                  SizedBox(height: hl.space.md),
                  Expanded(
                    child: ListView(
                      children: <Widget>[
                        for (final Map<String, dynamic> m in msgs)
                          Align(
                            alignment: asString(m['from']) == 'admin' ? Alignment.centerRight : Alignment.centerLeft,
                            child: Container(
                              constraints: const BoxConstraints(maxWidth: 560),
                              margin: EdgeInsets.only(bottom: hl.space.sm),
                              padding: EdgeInsets.all(hl.space.md),
                              decoration: BoxDecoration(
                                color: asBool(m['internal']) ? hl.colors.tint(hl.colors.warning, 0.15) : (asString(m['from']) == 'admin' ? hl.colors.tint(hl.colors.accent, 0.12) : hl.colors.recess),
                                borderRadius: BorderRadius.circular(hl.radius.md),
                              ),
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: <Widget>[
                                  Text(asString(m['body']), style: hl.type.body),
                                  SizedBox(height: hl.space.xs),
                                  Text('${asBool(m['internal']) ? 'Internal note · ' : ''}${formatWhen(m['at'])}', style: hl.type.caption.copyWith(color: hl.colors.ink2)),
                                ],
                              ),
                            ),
                          ),
                      ],
                    ),
                  ),
                  if (widget.session.canSupport && status != 'closed') ...<Widget>[
                    if (_canned.isNotEmpty)
                      Wrap(
                        spacing: hl.space.xs,
                        children: <Widget>[
                          for (final Map<String, dynamic> c in _canned.take(8)) ActionChip(label: Text(asString(c['title'])), onPressed: () => setState(() => _reply.text = asString(c['body_en']))),
                        ],
                      ),
                    SizedBox(height: hl.space.sm),
                    TextField(
                      controller: _reply,
                      minLines: 2,
                      maxLines: 5,
                      decoration: const InputDecoration(labelText: 'Reply', border: OutlineInputBorder()),
                    ),
                    Row(
                      children: <Widget>[
                        Checkbox(value: _internal, onChanged: (bool? v) => setState(() => _internal = v == true)),
                        const Text('Internal note (they do not see it)'),
                        const Spacer(),
                        PopupMenuButton<String>(
                          tooltip: 'Set status',
                          onSelected: _status,
                          itemBuilder: (_) => ticketStatuses.entries
                              .where((MapEntry<String, String> e) => e.key != status)
                              .map((MapEntry<String, String> e) => PopupMenuItem<String>(value: e.key, child: Text(e.value)))
                              .toList(),
                          child: Padding(padding: EdgeInsets.all(hl.space.sm), child: const Text('Set status')),
                        ),
                        SizedBox(width: hl.space.sm),
                        FilledButton.icon(onPressed: _busy ? null : _send, icon: const Icon(FluentIcons.send_24_regular, size: 18), label: const Text('Send')),
                      ],
                    ),
                  ],
                ],
              ),
            );
          },
        ),
      ),
    );
  }
}
