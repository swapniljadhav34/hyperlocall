// ServiceGate guards every page that belongs to one service (booking, logistics, scrap): when the
// start call does not list the service here — switched off, testing for others, or not in this
// city — the page is the generic not-found view, exactly like a link that never existed. A service
// in directory mode opens its Directory instead of an order flow.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import '../screens/directory.dart';
import '../state.dart';
import 'common.dart';

/// ServiceGate shows [child] only while [serviceKey] is visible and orderable here.
class ServiceGate extends ConsumerWidget {
  /// Creates the gate.
  const ServiceGate({super.key, required this.serviceKey, required this.routeName, required this.child});

  /// serviceKey is the service the page belongs to.
  final String serviceKey;

  /// routeName is the page's route (for Back).
  final String routeName;

  /// child is the page.
  final Widget child;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final Experience? data = ref.watch(experienceProvider).data;
    if (data == null) {
      return PageFrame(title: '', routeName: routeName, body: const ListSkeleton());
    }
    final ServiceTab? tab = data.tab(serviceKey);
    if (tab == null) {
      return NotFoundPage(routeName: routeName);
    }
    if (tab.isDirectory) {
      return DirectoryScreen(serviceKey: serviceKey);
    }
    return child;
  }
}
