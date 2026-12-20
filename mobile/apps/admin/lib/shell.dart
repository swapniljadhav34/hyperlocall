// The console frame: left navigation rail (icons + labels), top bar (search, environment badge,
// the admin's menu) and the page, at most 1280 wide.

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import 'screens/catalog.dart';
import 'screens/connections.dart';
import 'screens/exports.dart';
import 'screens/maintenance.dart';
import 'screens/marketing.dart';
import 'screens/money.dart';
import 'screens/orders.dart';
import 'screens/partners.dart';
import 'screens/pilots.dart';
import 'screens/places.dart';
import 'screens/pricing.dart';
import 'screens/sentinel.dart';
import 'screens/studio.dart';
import 'screens/support.dart';
import 'screens/switchboard.dart';
import 'screens/system.dart';
import 'session.dart';
import 'tools.dart';
import 'ui.dart';

/// _Page is one place in the navigation rail.
class _Page {
  const _Page(this.label, this.icon, this.build, {this.allowed});

  /// label is the rail text.
  final String label;

  /// icon is the rail icon.
  final IconData icon;

  /// build makes the page.
  final Widget Function(Session session, ValueNotifier<String> search, ConsoleTools tools) build;

  /// allowed hides the page from roles the server would refuse (null = everyone).
  final bool Function(Session session)? allowed;
}

/// _pages are the console's places, in rail order.
final List<_Page> _pages = <_Page>[
  _Page('Overview', FluentIcons.home_24_regular, (Session s, ValueNotifier<String> q, ConsoleTools _) => OverviewPage(session: s)),
  _Page('Orders', FluentIcons.receipt_24_regular, (Session s, ValueNotifier<String> q, ConsoleTools _) => OrdersHub(session: s, search: q)),
  _Page('Support', FluentIcons.chat_help_24_regular, (Session s, ValueNotifier<String> q, ConsoleTools _) => SupportHub(session: s, search: q)),
  _Page('Switchboard', FluentIcons.toggle_right_24_regular, (Session s, ValueNotifier<String> q, ConsoleTools _) => SwitchboardPage(session: s, search: q)),
  _Page('Connections', FluentIcons.plug_connected_24_regular, (Session s, ValueNotifier<String> q, ConsoleTools _) => ConnectionsPage(session: s, search: q)),
  _Page('Partners', FluentIcons.building_shop_24_regular, (Session s, ValueNotifier<String> q, ConsoleTools _) => PartnersPage(session: s, search: q)),
  _Page('Pilots', FluentIcons.vehicle_motorcycle_24_regular, (Session s, ValueNotifier<String> q, ConsoleTools _) => PilotsPage(session: s, search: q)),
  _Page('Catalog', FluentIcons.box_24_regular, (Session s, ValueNotifier<String> q, ConsoleTools t) => CatalogHub(session: s, search: q, tools: t)),
  _Page('Marketing', FluentIcons.megaphone_24_regular, (Session s, ValueNotifier<String> q, ConsoleTools _) => MarketingHub(session: s, search: q)),
  _Page('Studio', FluentIcons.design_ideas_24_regular, (Session s, ValueNotifier<String> q, ConsoleTools _) => StudioHub(session: s, search: q)),
  _Page('Money', FluentIcons.money_24_regular, (Session s, ValueNotifier<String> q, ConsoleTools t) => MoneyHub(session: s, search: q, tools: t),
      allowed: (Session s) => s.canFinance || s.canSupport),
  _Page('Pricing & commission', FluentIcons.money_calculator_24_regular, (Session s, ValueNotifier<String> q, ConsoleTools _) => PricingPage(session: s)),
  _Page('Places', FluentIcons.map_24_regular, (Session s, ValueNotifier<String> q, ConsoleTools _) => PlacesHub(session: s, search: q)),
  _Page('Sentinel', FluentIcons.heart_pulse_24_regular, (Session s, ValueNotifier<String> q, ConsoleTools t) => SentinelPage(session: s, search: q, tools: t),
      allowed: (Session s) => s.canWatchOps),
  _Page('System', FluentIcons.server_24_regular, (Session s, ValueNotifier<String> q, ConsoleTools t) => SystemHub(session: s, search: q, tools: t),
      allowed: (Session s) => s.canWatchOps),
  _Page('Maintenance', FluentIcons.wrench_24_regular, (Session s, ValueNotifier<String> q, ConsoleTools _) => MaintenancePage(session: s)),
  _Page('CA exports', FluentIcons.document_table_24_regular, (Session s, ValueNotifier<String> q, ConsoleTools t) => ExportsPage(session: s, saveFile: t.saveFile),
      allowed: (Session s) => s.canFinance),
];

/// AdminShell is the signed-in console.
class AdminShell extends StatefulWidget {
  /// Creates the shell.
  const AdminShell({super.key, required this.session, required this.tools});

  /// session is who is signed in.
  final Session session;

  /// tools are the browser helpers (downloads, file choosing, preview animation).
  final ConsoleTools tools;

  @override
  State<AdminShell> createState() => _AdminShellState();
}

class _AdminShellState extends State<AdminShell> {
  /// _index is the open page among the allowed ones.
  int _index = 0;

  /// _search is the top-bar search text; pages filter by it.
  final ValueNotifier<String> _search = ValueNotifier<String>('');

  /// _searchBox edits the search text.
  final TextEditingController _searchBox = TextEditingController();

  @override
  void dispose() {
    _search.dispose();
    _searchBox.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final Session s = widget.session;
    final List<_Page> pages = _pages.where((_Page p) => p.allowed == null || p.allowed!(s)).toList();
    final _Page page = pages[_index.clamp(0, pages.length - 1)];
    final bool wide = MediaQuery.sizeOf(context).width >= 1100;
    return Scaffold(
      body: Row(
        children: <Widget>[
          LayoutBuilder(
            builder: (BuildContext context, BoxConstraints box) => SingleChildScrollView(
              child: ConstrainedBox(
                constraints: BoxConstraints(minHeight: box.maxHeight),
                child: IntrinsicHeight(
                  child: NavigationRail(
            extended: wide,
            minExtendedWidth: 200,
            backgroundColor: hl.colors.surface,
            selectedIndex: _index.clamp(0, pages.length - 1),
            labelType: wide ? NavigationRailLabelType.none : NavigationRailLabelType.all,
            leading: Padding(
              padding: EdgeInsets.symmetric(vertical: hl.space.lg),
              child: Text(wide ? 'HyperLocall' : 'HL', style: hl.type.heading.copyWith(color: hl.colors.ink)),
            ),
            onDestinationSelected: (int i) => setState(() {
              _index = i;
              _searchBox.clear();
              _search.value = '';
            }),
            destinations: pages
                .map((_Page p) => NavigationRailDestination(icon: Icon(p.icon), label: Text(p.label)))
                .toList(),
                  ),
                ),
              ),
            ),
          ),
          VerticalDivider(width: 1, color: hl.colors.hairline),
          Expanded(
            child: Column(
              children: <Widget>[
                _TopBar(session: s, searchBox: _searchBox, onSearch: (String q) => _search.value = q.trim()),
                Divider(height: 1, color: hl.colors.hairline),
                Expanded(
                  child: Align(
                    alignment: Alignment.topCenter,
                    child: ConstrainedBox(
                      constraints: const BoxConstraints(maxWidth: 1280),
                      child: KeyedSubtree(key: ValueKey<String>(page.label), child: page.build(s, _search, widget.tools)),
                    ),
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

/// _TopBar holds the search box, the environment badge and the admin's menu.
class _TopBar extends StatelessWidget {
  const _TopBar({required this.session, required this.searchBox, required this.onSearch});

  /// session is who is signed in.
  final Session session;

  /// searchBox is the search text.
  final TextEditingController searchBox;

  /// onSearch is called as the text changes.
  final ValueChanged<String> onSearch;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final String name = asStringOr(session.admin['name'], asStringOr(session.admin['email'], 'Admin'));
    return Container(
      color: hl.colors.surface,
      padding: EdgeInsets.symmetric(horizontal: hl.space.xl, vertical: hl.space.md),
      child: Row(
        children: <Widget>[
          Expanded(
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 420),
              child: TextField(
                key: const Key('top-search'),
                controller: searchBox,
                onChanged: onSearch,
                decoration: InputDecoration(
                  isDense: true,
                  prefixIcon: const Icon(FluentIcons.search_24_regular),
                  hintText: 'Search this page',
                  filled: true,
                  fillColor: hl.colors.recess,
                  border: OutlineInputBorder(borderRadius: BorderRadius.circular(hl.radius.pill), borderSide: BorderSide.none),
                ),
              ),
            ),
          ),
          const Spacer(),
          Pill(
            key: const Key('env-badge'),
            text: session.production ? 'PROD' : 'STAGING',
            colour: session.production ? hl.colors.danger : hl.colors.warning,
            icon: session.production ? FluentIcons.globe_24_regular : FluentIcons.beaker_24_regular,
          ),
          SizedBox(width: hl.space.lg),
          PopupMenuButton<String>(
            key: const Key('admin-menu'),
            tooltip: 'Account',
            onSelected: (String v) {
              if (v == 'out') {
                session.signOut();
              }
            },
            itemBuilder: (BuildContext context) => <PopupMenuEntry<String>>[
              PopupMenuItem<String>(enabled: false, child: Text('$name · ${words(session.role)}')),
              const PopupMenuItem<String>(value: 'out', child: Text('Sign out')),
            ],
            child: CircleAvatar(
              backgroundColor: hl.colors.tint(hl.colors.accent, 0.2),
              child: Text(name.isEmpty ? 'A' : name[0].toUpperCase(), style: hl.type.label),
            ),
          ),
        ],
      ),
    );
  }
}

/// asStringOr reads text, using [fallback] when it is empty.
String asStringOr(Object? value, String fallback) {
  final String s = value is String ? value.trim() : '';
  return s.isEmpty ? fallback : s;
}
