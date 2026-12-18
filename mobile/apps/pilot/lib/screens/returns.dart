// A return pickup the pilot has taken: collect the item from the customer with their return code,
// then hand it to the store with the store's Return OTP. Pay is direct, never through HyperLocall:
// the customer pays at pickup when they changed their mind, the store pays at handover when the
// fault was the store's. A return never uses the pilot's tokens. The customer's phone is never shown.

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../state.dart';
import '../ui/sos.dart';

/// ReturnLegScreen is one return pickup.
class ReturnLegScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const ReturnLegScreen({super.key, required this.returnId});

  /// returnId is the return.
  final String returnId;

  @override
  ConsumerState<ReturnLegScreen> createState() => _ReturnLegScreenState();
}

/// _ReturnLegScreenState runs the two steps.
class _ReturnLegScreenState extends ConsumerState<ReturnLegScreen> {
  /// _code is the customer's return code, then the store's Return OTP.
  final TextEditingController _code = TextEditingController();

  /// _working is true while a step runs.
  bool _working = false;

  @override
  void dispose() {
    _code.dispose();
    super.dispose();
  }

  /// _path is the return's server address.
  String get _path => '/v1/pilot/returns/${Uri.encodeComponent(widget.returnId)}';

  /// _step sends the code for the current step.
  Future<void> _step(bool collected) async {
    setState(() => _working = true);
    try {
      await ref.read(apiProvider).post(collected ? '$_path/handover' : '$_path/pickup', body: <String, dynamic>{'code': _code.text.trim()});
      _code.clear();
      ref.invalidate(myReturnsProvider);
      ref.invalidate(cashProvider);
      if (!mounted) {
        return;
      }
      if (collected) {
        showHlToast(context, tr('Handed to the store. Well done!'));
        context.go('/duty');
      } else {
        showHlToast(context, tr('Collected. Now take it to the store.'));
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _working = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final AsyncValue<List<Map<String, dynamic>>> legs = ref.watch(myReturnsProvider);
    return HlPage(
      title: tr('Return pickup'),
      onBack: () => goBack(context, 'return_leg'),
      actions: const <Widget>[SosButton()],
      body: legs.when(
        loading: () => const ListSkeleton(),
        error: (Object e, _) => HlErrorMessage(error: e, onRetry: () => ref.invalidate(myReturnsProvider)),
        data: (List<Map<String, dynamic>> list) {
          final Map<String, dynamic>? r = list.where((Map<String, dynamic> x) => asString(x['return_id']) == widget.returnId).firstOrNull;
          if (r == null) {
            return Center(
              child: StateMessage(
                lottieKey: 'all.empty_search',
                title: tr('This return is not on your list.'),
                body: tr('It may be finished already, or taken by another pilot.'),
              ),
            );
          }
          return _body(t, r);
        },
      ),
    );
  }

  /// _body is the step the return is at.
  Widget _body(HlThemeData t, Map<String, dynamic> r) {
    final bool collected = asString(r['status']) == 'picked_up';
    final bool customerPays = asString(r['paid_by']) == 'customer';
    final int pay = asInt(r['pay_paise']);
    final Map<String, dynamic> a = asMap(r['pickup_address']);
    final String place = <String>[asString(a['line1']), asString(a['line2']), asString(a['landmark']), asString(a['city']), asString(a['pincode'])]
        .where((String s) => s.isNotEmpty)
        .join(', ');
    final String vehicle = asString(pilotOf(ref.watch(meProvider).value)['vehicle_class']);
    final int items = asInt(r['items']);
    return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
      Wrap(spacing: t.space.md, runSpacing: t.space.xs, crossAxisAlignment: WrapCrossAlignment.center, children: <Widget>[
        Text('#${asString(r['order_code'])}', style: t.type.display),
        StatusPill(text: collected ? tr('Going to the store') : tr('Collect from the customer'), colour: t.colors.link),
      ]),
      Text(<String>[serviceName(r['service']), tr('{n} items', {'n': items})].where((String s) => s.isNotEmpty).join(' · '), style: t.type.caption),
      SizedBox(height: t.space.md),
      StepLine(steps: <StepItem>[
        StepItem(title: tr('Collect with the customer’s return code'), state: collected ? StepPhase.done : StepPhase.current),
        StepItem(title: tr('Hand to the store with its Return OTP'), state: collected ? StepPhase.current : StepPhase.future),
      ]),
      SizedBox(height: t.space.lg),
      if (collected)
        _place(t, FluentIcons.building_shop_24_regular, asString(r['store_name']), asString(r['store_address']), r['store_location'], vehicle)
      else ...<Widget>[
        _place(t, FluentIcons.home_24_filled, asString(a['receiver_name'], tr('Customer')), place, r['pickup_location'], vehicle),
        if (asString(a['instructions']).isNotEmpty)
          Padding(padding: EdgeInsets.only(top: t.space.sm), child: Text(tr('Note: {note}', {'note': asString(a['instructions'])}), style: t.type.body)),
      ],
      Padding(
        padding: EdgeInsets.only(top: t.space.sm),
        child: HlCard(
          colour: t.colors.tint(t.colors.success, 0.14),
          child: Row(children: <Widget>[
            Icon(FluentIcons.payment_24_regular, color: t.colors.success),
            SizedBox(width: t.space.md),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(
                    customerPays
                        ? tr('The customer pays you {amount} at pickup', {'amount': formatRupees(pay)})
                        : tr('The store pays you {amount} at handover', {'amount': formatRupees(pay)}),
                    style: t.type.heading),
                Text(tr('Paid to you directly. Confirm it in Money once it is in your hand. No tokens are used.'), style: t.type.caption),
              ]),
            ),
          ]),
        ),
      ),
      SizedBox(height: t.space.lg),
      Text(collected ? tr('Hand over') : tr('Collect'), style: t.type.heading),
      Text(collected ? tr('Ask the store for the Return OTP.') : tr('Check the item, then ask the customer for the return code.'), style: t.type.caption),
      SizedBox(height: t.space.sm),
      HlField(
        controller: _code,
        hint: collected ? tr('Return OTP') : tr('Customer’s return code'),
        keyboard: TextInputType.number,
        formatters: <TextInputFormatter>[FilteringTextInputFormatter.digitsOnly],
        maxLength: 6,
      ),
      SizedBox(height: t.space.lg),
      SlideToConfirm(label: collected ? tr('Slide when handed to the store') : tr('Slide when collected'), busy: _working, onConfirmed: () => _step(collected)),
    ]);
  }

  /// _place shows a place with a Directions button.
  Widget _place(HlThemeData t, IconData icon, String title, String detail, Object? at, String vehicle) {
    final LatLng? p = latLngOf(at);
    return HlCard(
      child: Row(children: <Widget>[
        IconBadge(icon: icon, colour: t.colors.accent, size: 44),
        SizedBox(width: t.space.md),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text(title, style: t.type.label),
            if (detail.isNotEmpty) Text(detail, style: t.type.caption),
          ]),
        ),
        if (p != null) HlIconButton(icon: FluentIcons.navigation_24_regular, label: tr('Directions'), onPressed: () => openExternal(mapsLink(p.latitude, p.longitude, vehicle))),
      ]),
    );
  }
}
