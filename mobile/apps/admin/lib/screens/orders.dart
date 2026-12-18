// Orders and dispatch: every order with its lines, timeline and money; support's actions on it
// (cancel with a cause, assign a pilot, open a geofence, confirm a payment); the live pilots; SOS
// alerts; and the dispute queues (returns a store refused, scrap payments, service claims).

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../ui.dart';
import 'resource.dart';

/// orderStatuses are the order list filter.
const Map<String, String> orderStatuses = <String, String>{
  '': 'All',
  'payment_pending': 'Payment pending',
  'placed': 'Placed',
  'accepted': 'Accepted',
  'packing': 'Packing',
  'ready': 'Ready',
  'picked_up': 'Picked up',
  'started': 'Started',
  'delivered': 'Delivered',
  'completed': 'Completed',
  'cancelled': 'Cancelled',
};

/// OrdersHub is the orders and dispatch place.
class OrdersHub extends StatelessWidget {
  /// Creates the hub.
  const OrdersHub({super.key, required this.session, required this.search});

  /// session is who is signed in.
  final Session session;

  /// search is the top-bar text.
  final ValueNotifier<String> search;

  @override
  Widget build(BuildContext context) {
    final Session s = session;
    return HubPage(
      tabs: <(String, Widget)>[
        ('Orders', _orders(s)),
        (
          'Live pilots',
          ResourcePage(
            session: s,
            search: search,
            title: 'Live pilots',
            subtitle: 'Pilots on duty now and the orders they carry.',
            path: '/v1/admin/live/pilots',
            listKey: 'pilots',
            columns: <Col>[
              Col('Name', (Map<String, dynamic> r) => asString(r['name'])),
              Col('Status', (Map<String, dynamic> r) => StatusText(asString(r['status']))),
              Col('Tier', (Map<String, dynamic> r) => words(asString(r['tier']))),
              Col('Vehicle', (Map<String, dynamic> r) => words(asString(r['vehicle']))),
              Col('Orders', (Map<String, dynamic> r) => asInt(r['orders'])),
            ],
          ),
        ),
        (
          'SOS',
          ResourcePage(
            session: s,
            search: search,
            title: 'SOS alerts',
            subtitle: 'A pilot or customer asked for help. Acknowledge at once, then close with what was done.',
            path: '/v1/admin/sos',
            listKey: 'alerts',
            filters: const <Filter>[
              Filter('status', 'Status', <String, String>{'': 'Open', 'acknowledged': 'Acknowledged', 'closed': 'Closed'}),
            ],
            actions: <RowAction>[
              RowAction(
                'Acknowledge',
                (BuildContext c, Map<String, dynamic> r) async {
                  return act(c, () => s.api.post('/v1/admin/sos/${asString(r['id'])}/ack', body: <String, dynamic>{'note': 'Seen by support'}), done: 'Acknowledged.');
                },
                icon: FluentIcons.eye_24_regular,
                when: (Map<String, dynamic> r) => asString(r['status']) == 'open',
              ),
              RowAction(
                'Close',
                (BuildContext c, Map<String, dynamic> r) async {
                  final String? note = await askNote(c, title: 'Close this alert', label: 'What was done');
                  if (note == null || !c.mounted) {
                    return false;
                  }
                  return act(c, () => s.api.post('/v1/admin/sos/${asString(r['id'])}/close', body: <String, dynamic>{'note': note}), done: 'Alert closed.');
                },
                icon: FluentIcons.checkmark_24_regular,
                when: (Map<String, dynamic> r) => asString(r['status']) != 'closed',
              ),
            ],
            onOpen: (BuildContext c, Map<String, dynamic> r) => showRecord(c, title: 'SOS alert', row: r),
          ),
        ),
        (
          'Returns',
          ResourcePage(
            session: s,
            search: search,
            title: 'Returns',
            subtitle: 'Disputed returns are ones the store refused; decide them here. Both sides see your note.',
            path: '/v1/admin/returns',
            listKey: 'returns',
            filters: const <Filter>[
              Filter('status', 'Status', <String, String>{
                'disputed': 'Disputed',
                'needs_review': 'Needs review',
                'approved': 'Approved',
                'picked_up': 'Picked up',
                'at_store': 'At store',
                'accepted': 'Accepted',
                'refunded': 'Refunded',
                'rejected': 'Rejected',
                'cancelled': 'Cancelled',
              }, initial: 'disputed'),
            ],
            columns: <Col>[
              Col('Order', (Map<String, dynamic> r) => asString(r['order_code'])),
              Col('Store', (Map<String, dynamic> r) => asString(r['store_name'])),
              Col('Reason', (Map<String, dynamic> r) => words(asString(r['reason']))),
              Col('Value', (Map<String, dynamic> r) => rupees(asInt(r['item_value_paise']))),
              Col('Status', (Map<String, dynamic> r) => StatusText(asString(r['status']))),
              Col('Opened', (Map<String, dynamic> r) => formatWhen(r['created_at'])),
            ],
            actions: <RowAction>[
              RowAction(
                'Decide',
                (BuildContext c, Map<String, dynamic> r) async {
                  final Map<String, dynamic>? v = await askForm(
                    c,
                    title: 'Decide return ${asString(r['order_code'])}',
                    confirm: 'Decide',
                    note: asString(r['note']),
                    fields: const <Field>[
                      Field('approve', 'Approve the return (refund the customer)', kind: FieldKind.toggle, initial: true),
                      Field('note', 'Decision note', example: 'Photo shows the seal was broken', kind: FieldKind.multiline, required: true),
                    ],
                  );
                  if (v == null || !c.mounted) {
                    return false;
                  }
                  return act(c, () => s.api.post('/v1/admin/returns/${asString(r['id'])}/decide', body: v), done: 'Return decided.');
                },
                icon: FluentIcons.gavel_24_regular,
                when: (Map<String, dynamic> r) => asString(r['status']) == 'disputed',
              ),
            ],
            onOpen: (BuildContext c, Map<String, dynamic> r) => showRecord(c, title: 'Return', row: r),
          ),
        ),
        (
          'Scrap disputes',
          ResourcePage(
            session: s,
            search: search,
            title: 'Scrap disputes',
            subtitle: 'The customer says the dealer did not pay. Received completes the pickup; not received cancels it with the dealer at fault.',
            path: '/v1/admin/scrap/disputes',
            listKey: 'disputes',
            columns: <Col>[
              Col('Order', (Map<String, dynamic> r) => asString(r['code'])),
              Col('Dealer', (Map<String, dynamic> r) => asString(r['dealer_name'])),
              Col('Value', (Map<String, dynamic> r) => rupees(asInt(r['value_paise']))),
              Col('Customer says', (Map<String, dynamic> r) => asString(r['dispute_note'])),
              Col('Since', (Map<String, dynamic> r) => formatWhen(r['disputed_at'])),
            ],
            actions: <RowAction>[
              RowAction('Resolve', (BuildContext c, Map<String, dynamic> r) async {
                final Map<String, dynamic>? v = await askForm(
                  c,
                  title: 'Resolve ${asString(r['code'])}',
                  confirm: 'Resolve',
                  fields: const <Field>[
                    Field('received', 'The customer received the money', kind: FieldKind.toggle),
                    Field('note', 'Decision note', example: 'Photo shows the seal was broken', kind: FieldKind.multiline, required: true),
                  ],
                );
                if (v == null || !c.mounted) {
                  return false;
                }
                return act(c, () => s.api.post('/v1/admin/scrap/${asString(r['order_id'])}/resolve', body: v), done: 'Pickup resolved.');
              }, icon: FluentIcons.gavel_24_regular),
            ],
          ),
        ),
        (
          'Service claims',
          ResourcePage(
            session: s,
            search: search,
            title: 'Service claims',
            subtitle: 'Claims the professional and customer could not settle. Write the decision; both see it.',
            path: '/v1/admin/claims',
            listKey: 'claims',
            filters: const <Filter>[
              Filter('status', 'Status', <String, String>{'': 'Escalated', 'open': 'Open', 'revisit': 'Revisit', 'resolved': 'Resolved', 'rejected': 'Rejected', 'closed': 'Closed'}),
            ],
            actions: <RowAction>[
              RowAction(
                'Decide',
                (BuildContext c, Map<String, dynamic> r) async {
                  final String? note = await askNote(c, title: 'Decide this claim', label: 'Decision', confirm: 'Close claim');
                  if (note == null || !c.mounted) {
                    return false;
                  }
                  return act(c, () => s.api.post('/v1/admin/claims/${asString(r['id'])}/decide', body: <String, dynamic>{'note': note}), done: 'Claim closed.');
                },
                icon: FluentIcons.gavel_24_regular,
                when: (Map<String, dynamic> r) => asString(r['status']) == 'escalated',
              ),
            ],
            onOpen: (BuildContext c, Map<String, dynamic> r) => showRecord(c, title: 'Claim', row: r),
          ),
        ),
      ],
    );
  }

  Widget _orders(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Orders',
    subtitle: 'Open an order for its lines, timeline, bill and support actions.',
    path: '/v1/admin/orders',
    listKey: 'orders',
    filters: const <Filter>[Filter('status', 'Status', orderStatuses)],
    columns: <Col>[
      Col('Code', (Map<String, dynamic> r) => asString(r['code'])),
      Col('Kind', (Map<String, dynamic> r) => words(asString(r['kind']))),
      Col('Store', (Map<String, dynamic> r) => asString(r['store_name'])),
      Col('Status', (Map<String, dynamic> r) => StatusText(asString(r['status']))),
      Col('Payment', (Map<String, dynamic> r) => words(asString(r['payment_status']))),
      Col('Total', (Map<String, dynamic> r) => rupees(asInt(r['total_paise']))),
      Col('Placed', (Map<String, dynamic> r) => formatWhen(r['created_at'])),
    ],
    onOpen: (BuildContext c, Map<String, dynamic> r) => showDialog<bool>(
      context: c,
      builder: (_) => OrderDetail(session: s, id: asString(r['id'])),
    ),
  );
}

/// OrderDetail shows one order and support's actions on it.
class OrderDetail extends StatefulWidget {
  /// Creates the detail for order [id].
  const OrderDetail({super.key, required this.session, required this.id});

  /// session is who is signed in.
  final Session session;

  /// id is the order.
  final String id;

  @override
  State<OrderDetail> createState() => _OrderDetailState();
}

class _OrderDetailState extends State<OrderDetail> {
  late Future<Map<String, dynamic>> _load = _fetch();

  /// _changed is true after an action, so the list reloads on close.
  bool _changed = false;

  /// _payments are the order's payments (for "Confirm payment": pick one, never type its id).
  List<Map<String, dynamic>> _payments = <Map<String, dynamic>>[];

  Future<Map<String, dynamic>> _fetch() async {
    final Map<String, dynamic> out = await widget.session.api.get('/v1/admin/orders/${widget.id}');
    _payments = asMapList(out['payments']);
    return asMap(out['order']);
  }

  void _reload() => setState(() {
    _changed = true;
    _load = _fetch();
  });

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Dialog(
      insetPadding: EdgeInsets.all(hl.space.xl),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 880, maxHeight: 820),
        child: FutureBuilder<Map<String, dynamic>>(
          future: _load,
          builder: (BuildContext context, AsyncSnapshot<Map<String, dynamic>> snap) {
            if (snap.hasError) {
              return Padding(
                padding: EdgeInsets.all(hl.space.xl),
                child: ErrorPanel(error: snap.error!, onRetry: _reload),
              );
            }
            if (!snap.hasData) {
              return const SizedBox(height: 240, child: Center(child: CircularProgressIndicator()));
            }
            final Map<String, dynamic> o = snap.data!;
            final String status = asString(o['status']);
            final bool open = status != 'delivered' && status != 'completed' && status != 'cancelled';
            return Padding(
              padding: EdgeInsets.all(hl.space.xl),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: <Widget>[
                  Row(
                    children: <Widget>[
                      Expanded(child: Text('Order ${asString(o['code'])}', style: hl.type.heading)),
                      StatusText(status),
                      IconButton(onPressed: () => Navigator.of(context).pop(_changed), icon: const Icon(FluentIcons.dismiss_24_regular)),
                    ],
                  ),
                  Text(
                    '${asString(o['store_name'])} · ${words(asString(o['kind']))} · ${words(asString(o['tier']))} · ${words(asString(o['payment_method']))} (${words(asString(o['payment_status']))})',
                    style: hl.type.body.copyWith(color: hl.colors.ink2),
                  ),
                  SizedBox(height: hl.space.md),
                  Expanded(
                    child: ListView(
                      children: <Widget>[
                        Text('Items', style: hl.type.label),
                        ...asMapList(o['lines']).map(
                          (Map<String, dynamic> l) => ListTile(dense: true, title: Text(asString(l['name'])), subtitle: Text('Qty ${asInt(l['qty'])}'), trailing: Text(rupees(asInt(l['line_paise'])))),
                        ),
                        const Divider(),
                        ...asMapList(asMap(o['bill'])['fees'])
                            .map((Map<String, dynamic> f) => ListTile(dense: true, title: Text(asString(f['label'])), trailing: Text(rupees(asInt(f['amount_paise']))))),
                        ListTile(
                          dense: true,
                          title: Text('Total', style: hl.type.label),
                          trailing: Text(rupees(asInt(o['total_paise'])), style: hl.type.label),
                        ),
                        ListTile(dense: true, title: const Text('Paid'), trailing: Text(rupees(asInt(o['paid_paise'])))),
                        if (asInt(o['refund_due_paise']) > 0) ListTile(dense: true, title: const Text('Refund due'), trailing: Text(rupees(asInt(o['refund_due_paise'])))),
                        const Divider(),
                        Text('Timeline', style: hl.type.label),
                        ...asMapList(o['history']).map(
                          (Map<String, dynamic> h) => ListTile(
                            dense: true,
                            leading: const Icon(FluentIcons.circle_small_24_filled),
                            title: Text(words(asString(h['status']))),
                            subtitle: Text(asString(h['note'])),
                            trailing: Text(formatWhen(h['at'])),
                          ),
                        ),
                        if (asMap(o['address']).isNotEmpty) ...<Widget>[
                          const Divider(),
                          Text('Address', style: hl.type.label),
                          Text('${asString(asMap(o['address'])['line1'])}, ${asString(asMap(o['address'])['city'])}'),
                        ],
                      ],
                    ),
                  ),
                  SizedBox(height: hl.space.md),
                  Wrap(
                    alignment: WrapAlignment.end,
                    spacing: hl.space.sm,
                    runSpacing: hl.space.sm,
                    children: <Widget>[
                      if (asString(o['payment_status']) != 'paid' && open)
                        OutlinedButton.icon(onPressed: () => _confirmPayment(o), icon: const Icon(FluentIcons.money_24_regular, size: 18), label: const Text('Confirm payment')),
                      if (open && widget.session.canDispatch) ...<Widget>[
                        OutlinedButton.icon(onPressed: _assign, icon: const Icon(FluentIcons.vehicle_motorcycle_24_regular, size: 18), label: const Text('Assign pilot')),
                        OutlinedButton.icon(onPressed: _geofence, icon: const Icon(FluentIcons.location_24_regular, size: 18), label: const Text('Open geofence')),
                      ],
                      if (open && widget.session.canSupport)
                        FilledButton.icon(
                          style: FilledButton.styleFrom(backgroundColor: hl.colors.danger),
                          onPressed: _cancel,
                          icon: const Icon(FluentIcons.dismiss_circle_24_regular, size: 18),
                          label: const Text('Cancel order'),
                        ),
                    ],
                  ),
                ],
              ),
            );
          },
        ),
      ),
    );
  }

  Future<void> _cancel() async {
    final Map<String, dynamic>? v = await askForm(
      context,
      title: 'Cancel this order',
      confirm: 'Cancel order',
      note: 'The cause decides who pays any cancellation charge; waive removes it.',
      fields: const <Field>[
        Field('cause', 'Cause', kind: FieldKind.choice, options: <String, String>{'customer': 'Customer', 'store': 'Store', 'platform': 'Platform'}, initial: 'platform'),
        Field('reason', 'Reason (the customer sees it)', example: 'Item was out of stock at the shop', kind: FieldKind.multiline, required: true),
        Field('waive', 'Waive the cancellation charge', kind: FieldKind.toggle),
      ],
    );
    if (v == null || !mounted) {
      return;
    }
    if (await act(context, () => widget.session.api.post('/v1/admin/orders/${widget.id}/cancel', body: v), done: 'Order cancelled.')) {
      _reload();
    }
  }

  Future<void> _assign() async {
    List<Map<String, dynamic>> pilots = <Map<String, dynamic>>[];
    try {
      pilots = asMapList((await widget.session.api.get('/v1/admin/live/pilots'))['pilots']);
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
      return;
    }
    if (!mounted) {
      return;
    }
    if (pilots.isEmpty) {
      showDone(context, 'No pilot is on duty right now.');
      return;
    }
    final Map<String, dynamic>? v = await askForm(
      context,
      title: 'Assign a pilot',
      confirm: 'Assign',
      fields: <Field>[
        Field(
          'pilot_id',
          'Pilot',
          kind: FieldKind.choice,
          options: <String, String>{for (final Map<String, dynamic> p in pilots) asString(p['id']): '${asString(p['name'])} · ${words(asString(p['vehicle']))} · ${asInt(p['orders'])} orders'},
        ),
      ],
    );
    if (v == null || !mounted) {
      return;
    }
    if (await act(context, () => widget.session.api.post('/v1/admin/orders/${widget.id}/assign', body: v), done: 'Pilot assigned.')) {
      _reload();
    }
  }

  Future<void> _geofence() async {
    final Map<String, dynamic>? v = await askForm(
      context,
      title: 'Open the geofence',
      confirm: 'Open',
      note: 'Lets the pilot finish this leg away from the pin, for a short time. Use it when the pin is wrong.',
      fields: const <Field>[
        Field('leg', 'Leg', kind: FieldKind.choice, options: <String, String>{'pickup': 'Pickup', 'drop': 'Drop'}, initial: 'drop'),
        Field('reason', 'Reason', example: 'Item was out of stock at the shop', kind: FieldKind.multiline, required: true),
      ],
    );
    if (v == null || !mounted) {
      return;
    }
    if (await act(context, () => widget.session.api.post('/v1/admin/orders/${widget.id}/geofence-override', body: v), done: 'Geofence opened for the pilot.')) {
      _reload();
    }
  }

  Future<void> _confirmPayment(Map<String, dynamic> o) async {
    final Map<String, dynamic>? v = await askForm(
      context,
      title: 'Confirm a payment',
      confirm: 'Confirm',
      note: 'Use the bank statement: the UTR and the amount must match what arrived.',
      fields: <Field>[
        Field(
          'payment_id',
          'Which payment',
          kind: FieldKind.choice,
          required: true,
          initial: _payments.isEmpty ? null : asString(_payments.last['id']),
          options: <String, String>{
            for (final Map<String, dynamic> p in _payments)
              asString(p['id']):
                  '${rupees(asInt(p['amount_paise']))} · ${words(asString(p['provider']))} · ${words(asString(p['status']))}${asString(p['claimed_utr']).isEmpty ? '' : ' · UTR ${asString(p['claimed_utr'])}'}',
          },
          hint: _payments.isEmpty ? 'This order has no payment yet.' : 'Pick the payment the bank statement shows.',
        ),
        const Field('utr', 'UTR from the bank statement', required: true, example: '412345678901', hint: 'The 12-digit number next to the credit.'),
        Field('amount_paise', 'Amount', kind: FieldKind.rupees, who: 'Customer paid → Shop (match the bank statement)', initial: asInt(o['total_paise']), required: true),
      ],
    );
    if (v == null || !mounted) {
      return;
    }
    final String id = asString(v.remove('payment_id'));
    if (await act(context, () => widget.session.api.post('/v1/admin/payments/$id/confirm', body: v), done: 'Payment confirmed.')) {
      _reload();
    }
  }
}
