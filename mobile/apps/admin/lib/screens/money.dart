// Money: what the platform earned (fees, ads, GST owed, the break-even line), payouts to pilots
// and refunds (approve, export the bank file, mark sent), shop refunds in dispute, pilots' cash
// deposits, pilots' direct dues, held fee give-backs, fee coupons, commission invoices and the GST rate table.

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../tools.dart';
import '../ui.dart';
import 'resource.dart';

/// MoneyHub is the money place.
class MoneyHub extends StatelessWidget {
  /// Creates the hub.
  const MoneyHub({super.key, required this.session, required this.search, required this.tools});

  /// session is who is signed in.
  final Session session;

  /// search is the top-bar text.
  final ValueNotifier<String> search;

  /// tools save the bank file.
  final ConsoleTools tools;

  @override
  Widget build(BuildContext context) {
    final Session s = session;
    return HubPage(
      tabs: <(String, Widget)>[
        if (s.canFinance) ('Earnings', _earnings(s)),
        if (s.canFinance) ('Payouts', _payouts(s)),
        ('Shop refunds', _refunds(s)),
        if (s.canFinance) ('Cash deposits', _deposits(s)),
        ('Pilot dues', _dues(s)),
        if (s.canFinance) ('Fee give-backs', _restores(s)),
        if (s.canFinance) ('Fee coupons', _feeCoupons(s)),
        if (s.canFinance) ('GST rates', _hsn(s)),
      ],
    );
  }

  Widget _earnings(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Earnings',
    subtitle: 'What the platform kept each day of the last 30, after gateway fees. GST owed is not ours to keep.',
    path: '/v1/admin/money/earnings',
    listKey: 'days',
    headerActions: <HeaderAction>[
      HeaderAction('Commission invoices', (BuildContext c) async {
        final DateTime last = DateTime(DateTime.now().year, DateTime.now().month - 1);
        final Map<String, dynamic>? v = await askForm(
          c,
          title: 'Make commission invoices',
          confirm: 'Make',
          note: 'One GST invoice per shop for the commission of a month. Run it once the month is closed.',
          fields: <Field>[Field('period', 'Month', example: '2026-11', initial: '${last.year}-${last.month.toString().padLeft(2, '0')}', required: true, hint: 'YYYY-MM')],
        );
        if (v == null || !c.mounted) {
          return false;
        }
        return act(c, () => s.api.post('/v1/admin/invoices/commission', body: v), done: 'Commission invoices made.');
      }, icon: FluentIcons.document_24_regular),
    ],
    header: (BuildContext c, Map<String, dynamic> a) {
      final Map<String, dynamic> t = asMap(a['total']);
      return Wrap(
        spacing: 12,
        runSpacing: 12,
        children: <Widget>[
          Stat('Orders', asInt(t['orders']).toString(), icon: FluentIcons.receipt_24_regular),
          Stat('Order value', rupees(asInt(t['gmv_paise'])), icon: FluentIcons.cart_24_regular),
          Stat('Kept (net)', rupees(asInt(t['net_paise'])), icon: FluentIcons.money_24_regular),
          Stat('Per order', rupees(asInt(t['avg_earning_per_order_paise'])), icon: FluentIcons.calculator_24_regular),
          Stat('GST owed', rupees(asInt(t['gst_owed_paise'])), icon: FluentIcons.building_bank_24_regular),
          Stat('Monthly costs', rupees(asInt(a['monthly_cost_paise'])), icon: FluentIcons.wallet_24_regular),
          Stat('Break-even orders a day', asInt(a['break_even_orders_per_day']).toString(), icon: FluentIcons.target_24_regular),
        ],
      );
    },
    columns: <Col>[
      Col('Day', (Map<String, dynamic> r) => asString(r['day'])),
      Col('Orders', (Map<String, dynamic> r) => asInt(r['orders'])),
      Col('Shop fees', (Map<String, dynamic> r) => rupees(asInt(r['shop_fees_paise']))),
      Col('Pilot fees', (Map<String, dynamic> r) => rupees(asInt(r['pilot_fees_paise']))),
      Col('Platform fees', (Map<String, dynamic> r) => rupees(asInt(r['platform_fees_paise']))),
      Col('Ads', (Map<String, dynamic> r) => rupees(asInt(r['ads_paise']))),
      Col('Gateway', (Map<String, dynamic> r) => rupees(asInt(r['gateway_fees_paise']))),
      Col('Net', (Map<String, dynamic> r) => rupees(asInt(r['net_paise']))),
    ],
  );

  Widget _payouts(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Payouts',
    subtitle: 'Money we send out: pilot earnings and customer refunds. Approve, export the bank file, pay in the bank, then mark sent with the bank reference.',
    path: '/v1/admin/payouts',
    listKey: 'payouts',
    filters: const <Filter>[
      Filter('status', 'Status', <String, String>{
        '': 'All',
        'requested': 'Requested',
        'approved': 'Approved',
        'exported': 'In bank file',
        'sent': 'Sent',
        'failed': 'Failed',
        'cancelled': 'Cancelled',
      }),
    ],
    headerActions: <HeaderAction>[
      HeaderAction('Bank file', (BuildContext c) async {
        if (!await confirmAction(
          c,
          title: 'Export the bank file?',
          lines: const <String>['Every approved payout goes into one CSV for the bank and is marked "in bank file".', 'Upload it in net banking, then mark each one sent.'],
          confirmLabel: 'Export',
        )) {
          return false;
        }
        try {
          final List<int> bytes = await s.api.postBytes('/v1/admin/payouts/export');
          final DateTime n = DateTime.now();
          await tools.saveFile('payouts-${n.year}${n.month.toString().padLeft(2, '0')}${n.day.toString().padLeft(2, '0')}.csv', bytes, 'text/csv');
          return true;
        } on Object catch (e) {
          if (c.mounted) {
            showError(c, e);
          }
          return false;
        }
      }),
      HeaderAction('Pay a pilot', (BuildContext c) async {
        final Map<String, dynamic>? v = await askForm(
          c,
          title: 'Pay a pilot now',
          confirm: 'Create payout',
          note: 'For a pilot whose balance is due outside the weekly run.',
          fields: <Field>[
            Field('pilot_id', 'Pilot', kind: FieldKind.pick, pick: picks.pilot, required: true, hint: 'Tap and search by name or the last 4 digits of the phone.'),
            const Field('amount_paise', 'Amount', kind: FieldKind.rupees, who: Pays.usToPilot, required: true, example: '850'),
          ],
        );
        if (v == null || !c.mounted) {
          return false;
        }
        return act(c, () => s.api.post('/v1/admin/payouts/pilot', body: v), done: 'Payout requested. Approve it next.');
      }, icon: FluentIcons.vehicle_motorcycle_24_regular),
    ],
    actions: <RowAction>[
      RowAction(
        'Approve',
        (BuildContext c, Map<String, dynamic> r) => act(c, () => s.api.post('/v1/admin/payouts/${asString(r['id'])}/approve'), done: 'Approved.'),
        icon: FluentIcons.checkmark_24_regular,
        when: (Map<String, dynamic> r) => asString(r['status']) == 'requested',
      ),
      RowAction(
        'Mark sent',
        (BuildContext c, Map<String, dynamic> r) async {
          final Map<String, dynamic>? v = await askForm(c, title: 'Mark sent', confirm: 'Mark sent', fields: const <Field>[Field('bank_reference', 'Bank reference (UTR)', example: '412345678901', required: true)]);
          if (v == null || !c.mounted) {
            return false;
          }
          return act(c, () => s.api.post('/v1/admin/payouts/${asString(r['id'])}/sent', body: v), done: 'Marked sent.');
        },
        icon: FluentIcons.send_24_regular,
        when: (Map<String, dynamic> r) => asString(r['status']) == 'exported',
      ),
    ],
  );

  Widget _refunds(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Shop refunds',
    subtitle: 'Refunds a shop owes a customer directly. When they disagree whether it was paid, decide here.',
    path: '/v1/admin/refunds',
    listKey: 'refunds',
    actions: <RowAction>[
      if (s.canSupport)
        RowAction(
          'Decide',
          (BuildContext c, Map<String, dynamic> r) async {
            final Map<String, dynamic>? v = await askForm(
              c,
              title: 'Was this refund paid?',
              confirm: 'Decide',
              fields: const <Field>[
                Field('paid', 'The customer was paid', kind: FieldKind.toggle),
                Field('note', 'Decision note', example: 'Checked against the bank statement', kind: FieldKind.multiline, required: true),
              ],
            );
            if (v == null || !c.mounted) {
              return false;
            }
            return act(c, () => s.api.post('/v1/admin/refunds/${asString(r['id'])}/resolve', body: v), done: 'Refund decided.');
          },
          icon: FluentIcons.gavel_24_regular,
          when: (Map<String, dynamic> r) => asString(r['status']) == 'disputed',
        ),
    ],
    onOpen: (BuildContext c, Map<String, dynamic> r) => showRecord(c, title: 'Refund', row: r),
  );

  Widget _deposits(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Cash deposits',
    subtitle: 'Cash pilots collected and paid in. Confirm when it shows in the bank; dispute when it does not match.',
    path: '/v1/admin/cash-deposits',
    listKey: 'deposits',
    filters: const <Filter>[
      Filter('status', 'Status', <String, String>{'': 'Pending', 'confirmed': 'Confirmed', 'disputed': 'Disputed'}),
    ],
    actions: <RowAction>[
      RowAction(
        'Confirm',
        (BuildContext c, Map<String, dynamic> r) => act(c, () => s.api.post('/v1/admin/cash-deposits/${asString(r['id'])}/confirm', body: <String, dynamic>{'note': ''}), done: 'Deposit confirmed.'),
        icon: FluentIcons.checkmark_24_regular,
        when: (Map<String, dynamic> r) => asString(r['status']) == 'pending',
      ),
      RowAction(
        'Dispute',
        (BuildContext c, Map<String, dynamic> r) async {
          final String? note = await askNote(c, title: 'Dispute this deposit', label: 'What does not match', confirm: 'Dispute');
          if (note == null || !c.mounted) {
            return false;
          }
          return act(c, () => s.api.post('/v1/admin/cash-deposits/${asString(r['id'])}/dispute', body: <String, dynamic>{'note': note}), done: 'Disputed. The pilot sees your note.');
        },
        icon: FluentIcons.warning_24_regular,
        danger: true,
        when: (Map<String, dynamic> r) => asString(r['status']) == 'pending',
      ),
    ],
  );

  Widget _dues(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Pilot dues',
    subtitle: 'Money a shop or customer owes a pilot directly (free delivery, trip back, returns). Waive one when it should not be paid.',
    path: '/v1/admin/pilot-dues',
    listKey: 'dues',
    filters: const <Filter>[
      Filter('status', 'Status', <String, String>{'owed': 'Owed', 'received': 'Received', 'waived': 'Waived'}, initial: 'owed'),
    ],
    columns: <Col>[
      Col('Order', (Map<String, dynamic> r) => asString(r['order_code'])),
      Col('Pilot', (Map<String, dynamic> r) => asString(r['pilot_name'])),
      Col('Owed by', (Map<String, dynamic> r) => words(asString(r['payer_kind']))),
      Col('Reason', (Map<String, dynamic> r) => words(asString(r['reason']))),
      Col('Amount', (Map<String, dynamic> r) => rupees(asInt(r['amount_paise']))),
      Col('Status', (Map<String, dynamic> r) => StatusText(asString(r['status']))),
      Col('Since', (Map<String, dynamic> r) => formatWhen(r['created_at'])),
    ],
    actions: <RowAction>[
      if (s.canSupport)
        RowAction(
          'Waive',
          (BuildContext c, Map<String, dynamic> r) async {
            final String? reason = await askReason(c, title: 'Waive this due', confirmLabel: 'Waive');
            if (reason == null || !c.mounted) {
              return false;
            }
            return act(c, () => s.api.post('/v1/admin/pilot-dues/${asString(r['id'])}/waive', body: <String, dynamic>{'reason': reason}), done: 'Due waived.');
          },
          icon: FluentIcons.dismiss_circle_24_regular,
          danger: true,
          when: (Map<String, dynamic> r) => asString(r['status']) == 'owed',
        ),
    ],
  );

  Widget _restores(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Fee give-backs',
    subtitle: 'Our fee on a store-fault return, held because the store has many faulty returns. Release it to the store\'s prepaid tokens, or keep it.',
    path: '/v1/admin/return-restores',
    listKey: 'restores',
    filters: const <Filter>[
      Filter('status', 'Status', <String, String>{'held': 'Held', 'restored': 'Given back', 'released': 'Released', 'skipped': 'Kept'}, initial: 'held'),
    ],
    columns: <Col>[
      Col('Order', (Map<String, dynamic> r) => asString(r['order_code'])),
      Col('Store', (Map<String, dynamic> r) => asString(r['store_name'])),
      Col('Fee', (Map<String, dynamic> r) => rupees(asInt(r['commission_paise']))),
      Col('GST', (Map<String, dynamic> r) => rupees(asInt(r['gst_paise']))),
      Col('Faulty returns', (Map<String, dynamic> r) => '${(asInt(r['defect_rate_bp']) / 100).toStringAsFixed(1)}%'),
      Col('Status', (Map<String, dynamic> r) => StatusText(asString(r['status']))),
      Col('Since', (Map<String, dynamic> r) => formatWhen(r['created_at'])),
    ],
    actions: <RowAction>[
      RowAction(
        'Decide',
        (BuildContext c, Map<String, dynamic> r) async {
          final Map<String, dynamic>? v = await askForm(
            c,
            title: 'Give the fee back?',
            confirm: 'Decide',
            fields: const <Field>[
              Field('release', 'Give it back to the store', kind: FieldKind.toggle),
              Field('note', 'Decision note', example: 'Checked against the bank statement', kind: FieldKind.multiline, required: true),
            ],
          );
          if (v == null || !c.mounted) {
            return false;
          }
          return act(c, () => s.api.post('/v1/admin/return-restores/${asString(r['return_id'])}/decide', body: v), done: 'Decided.');
        },
        icon: FluentIcons.gavel_24_regular,
        when: (Map<String, dynamic> r) => asString(r['status']) == 'held',
      ),
    ],
    onOpen: (BuildContext c, Map<String, dynamic> r) => showRecord(c, title: 'Fee give-back', row: r),
  );

  Widget _feeCoupons(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Fee coupons',
    subtitle: 'Discounts on the fees a shop or pilot pays us. Give new ones from a shop or pilot page.',
    path: '/v1/admin/fee-coupons',
    listKey: 'coupons',
    actions: <RowAction>[
      RowAction(
        'Cancel',
        (BuildContext c, Map<String, dynamic> r) async {
          if (!await confirmAction(c, title: 'Cancel this fee coupon?', lines: const <String>['Fees go back to the normal rate from the next order.'], confirmLabel: 'Cancel coupon')) {
            return false;
          }
          if (!c.mounted) {
            return false;
          }
          return act(c, () => s.api.post('/v1/admin/fee-coupons/${asString(r['id'])}/cancel'), done: 'Fee coupon cancelled.');
        },
        icon: FluentIcons.dismiss_24_regular,
        danger: true,
        when: (Map<String, dynamic> r) => asString(r['status']) == 'active',
      ),
    ],
  );

  Widget _hsn(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'GST rates by HSN',
    subtitle: 'The GST rate for products whose HSN code starts with a prefix. Have your CA confirm every rate.',
    path: '/v1/admin/tax/hsn-rates',
    listKey: 'rates',
    header: (BuildContext c, Map<String, dynamic> a) => Text(asString(a['note']), style: c.hl.type.body.copyWith(color: c.hl.colors.warning)),
    columns: <Col>[
      Col('HSN starts with', (Map<String, dynamic> r) => asString(r['hsn_prefix'])),
      Col('Rate', (Map<String, dynamic> r) => '${asInt(r['rate_bp']) / 100}%'),
      Col('Only up to unit price', (Map<String, dynamic> r) => r['max_unit_price_paise'] == null ? 'Any price' : rupees(asInt(r['max_unit_price_paise']))),
      Col('Note', (Map<String, dynamic> r) => asString(r['note'])),
    ],
    headerActions: <HeaderAction>[HeaderAction('Add rate', (BuildContext c) => _editRate(c, s, const <String, dynamic>{}), primary: true)],
    actions: <RowAction>[
      RowAction('Edit', (BuildContext c, Map<String, dynamic> r) => _editRate(c, s, r), icon: FluentIcons.edit_24_regular),
      RowAction(
        'Delete',
        (BuildContext c, Map<String, dynamic> r) => act(c, () => s.api.delete('/v1/admin/tax/hsn-rates/${asInt(r['id'])}'), done: 'Rate deleted.'),
        icon: FluentIcons.delete_24_regular,
        danger: true,
      ),
    ],
  );

  static Future<bool> _editRate(BuildContext c, Session s, Map<String, dynamic> r) async {
    final Map<String, dynamic>? v = await askForm(
      c,
      title: r.isEmpty ? 'Add a GST rate' : 'Edit HSN ${asString(r['hsn_prefix'])}',
      fields: <Field>[
        Field('hsn_prefix', 'HSN starts with', example: '0401', initial: r['hsn_prefix'], required: true),
        Field('rate_bp', 'GST rate', kind: FieldKind.percent, who: 'Customer pays → Government (GST, the shop collects it)', initial: r['rate_bp'], required: true),
        Field('max_unit_price_paise', 'Only up to this unit price (optional)', kind: FieldKind.rupees, who: 'Rule: this rate only applies up to this price', initial: r['max_unit_price_paise']),
        Field('note', 'Note', example: 'Checked against the bank statement', initial: r['note']),
      ],
    );
    if (v == null || !c.mounted) {
      return false;
    }
    return act(c, () => s.api.put('/v1/admin/tax/hsn-rates', body: <String, dynamic>{'id': asInt(r['id']), ...v, 'note': asString(v['note'])}), done: 'Saved.');
  }
}
