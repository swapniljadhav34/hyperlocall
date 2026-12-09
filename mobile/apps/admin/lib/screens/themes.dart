// Theme Studio (S11): every theme pack with its workflow state, and a new pack started from the
// built-in look or copied from another pack. Opening a pack shows the studio (slots, live phone
// preview, token editor). The server checks every pack again on submit and publish.

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../tools.dart';
import '../ui.dart';
import 'theme_studio.dart';

/// ThemesPage lists theme packs and opens one in the studio.
class ThemesPage extends StatefulWidget {
  /// Creates the page.
  const ThemesPage({super.key, required this.session, required this.search, required this.tools});

  /// session is who is signed in.
  final Session session;

  /// search is the top-bar text (filters packs, then slots inside the studio).
  final ValueNotifier<String> search;

  /// tools choose files and say whether previews animate.
  final ConsoleTools tools;

  @override
  State<ThemesPage> createState() => _ThemesPageState();
}

class _ThemesPageState extends State<ThemesPage> {
  /// _packs are the theme packs, published first.
  List<Map<String, dynamic>> _packs = <Map<String, dynamic>>[];

  /// _slots are every animation slot a pack may fill (from the server's list).
  List<Map<String, dynamic>> _slots = <Map<String, dynamic>>[];

  /// _openId is the pack open in the studio (null = the list).
  String? _openId;

  bool _loading = true;
  Object? _error;

  @override
  void initState() {
    super.initState();
    _load();
  }

  /// _load reads the packs and the slot list.
  Future<void> _load() async {
    try {
      final Map<String, dynamic> res = await widget.session.api.get('/v1/admin/themes');
      if (!mounted) {
        return;
      }
      setState(() {
        _packs = asMapList(res['themes']);
        _slots = asMapList(res['animation_slots']);
        _loading = false;
        _error = null;
      });
    } on Object catch (e) {
      if (mounted) {
        setState(() {
          _loading = false;
          _error = e;
        });
      }
    }
  }

  /// _create starts a draft from the built-in look or as a copy of [copyOf], then opens it.
  Future<void> _create({String? copyOf, String? name}) async {
    final (String, String?)? choice = name != null ? (name, copyOf) : await _askNew();
    if (choice == null) {
      return;
    }
    try {
      final Map<String, dynamic> res = await widget.session.api.post('/v1/admin/themes', body: <String, dynamic>{
        'name': choice.$1,
        'scope': 'all',
        if (choice.$2 == null) 'tokens': builtInTokensJson else 'copy_of': choice.$2,
      });
      await _load();
      if (mounted) {
        setState(() => _openId = asString(res['id']));
        showDone(context, 'Draft “${choice.$1}” made.');
      }
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
    }
  }

  /// _askNew asks for the new pack's name and starting point. Returns (name, copy-of id or null).
  Future<(String, String?)?> _askNew() {
    final TextEditingController name = TextEditingController();
    String? from;
    return showDialog<(String, String?)>(
      context: context,
      builder: (BuildContext context) => StatefulBuilder(
        builder: (BuildContext context, StateSetter setState) {
          final bool ok = name.text.trim().length >= 2;
          return AlertDialog(
            title: const Text('New theme pack'),
            content: SizedBox(
              width: 440,
              child: Column(mainAxisSize: MainAxisSize.min, children: <Widget>[
                TextField(
                  key: const Key('new-theme-name'),
                  controller: name,
                  autofocus: true,
                  maxLength: 60,
                  onChanged: (_) => setState(() {}),
                  decoration: const InputDecoration(labelText: 'Name (like “Diwali 2026”)', border: OutlineInputBorder()),
                ),
                DropdownButtonFormField<String?>(
                  key: const Key('new-theme-from'),
                  initialValue: from,
                  decoration: const InputDecoration(labelText: 'Start from', border: OutlineInputBorder()),
                  items: <DropdownMenuItem<String?>>[
                    const DropdownMenuItem<String?>(value: null, child: Text('The built-in look')),
                    ..._packs.map((Map<String, dynamic> p) =>
                        DropdownMenuItem<String?>(value: asString(p['id']), child: Text('Copy of ${asString(p['name'])}'))),
                  ],
                  onChanged: (String? v) => setState(() => from = v),
                ),
              ]),
            ),
            actions: <Widget>[
              TextButton(onPressed: () => Navigator.of(context).pop(), child: const Text('Cancel')),
              FilledButton(
                key: const Key('new-theme-create'),
                onPressed: ok ? () => Navigator.of(context).pop((name.text.trim(), from)) : null,
                child: const Text('Make draft'),
              ),
            ],
          );
        },
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    if (_loading) {
      return const Center(child: CircularProgressIndicator());
    }
    if (_error != null) {
      return ErrorPanel(error: _error!, onRetry: _load);
    }
    final Map<String, dynamic>? open = _openId == null ? null : _packs.where((Map<String, dynamic> p) => asString(p['id']) == _openId).firstOrNull;
    if (open != null) {
      return ThemeStudio(
        key: ValueKey<String>('studio-$_openId'),
        session: widget.session,
        tools: widget.tools,
        search: widget.search,
        pack: open,
        slots: _slots,
        onBack: () => setState(() => _openId = null),
        onChanged: _load,
        onCopy: (String name) => _create(copyOf: _openId, name: name),
      );
    }
    return ValueListenableBuilder<String>(
      valueListenable: widget.search,
      builder: (BuildContext context, String q, _) {
        final String needle = q.toLowerCase();
        final List<Map<String, dynamic>> shown = _packs
            .where((Map<String, dynamic> p) => needle.isEmpty || '${p['name']} ${p['festival']} ${p['status']}'.toLowerCase().contains(needle))
            .toList();
        return ListView(
          padding: EdgeInsets.all(hl.space.xl),
          children: <Widget>[
            PageHeader(
              title: 'Theme Studio',
              subtitle: 'Change how every app looks without an app update. ${_slots.length} animation slots; packs go draft → submit → approve → publish.',
              actions: <Widget>[
                if (widget.session.canEditLook)
                  FilledButton.icon(key: const Key('new-theme'), onPressed: _create, icon: const Icon(Icons.add), label: const Text('New pack')),
              ],
            ),
            if (shown.isEmpty)
              Panel(child: Text(_packs.isEmpty ? 'No theme packs yet. The apps use their built-in look.' : 'No pack matches the search.', style: hl.type.body))
            else
              Panel(
                padding: EdgeInsets.zero,
                child: Column(children: <Widget>[
                  for (final Map<String, dynamic> p in shown) ...<Widget>[
                    _PackRow(pack: p, onOpen: () => setState(() => _openId = asString(p['id']))),
                    if (p != shown.last) Divider(height: 1, color: hl.colors.hairline),
                  ],
                ]),
              ),
          ],
        );
      },
    );
  }
}

/// packStatusColour colours a pack's workflow state.
Color packStatusColour(BuildContext context, String status) {
  final HlColors c = context.hl.colors;
  return switch (status) {
    'published' => c.success,
    'submitted' => c.link,
    'draft' => c.warning,
    _ => c.muted,
  };
}

/// packWhere says where a pack shows: its cities and app.
String packWhere(Map<String, dynamic> p) {
  final int cities = (p['city_ids'] is List) ? (p['city_ids'] as List<dynamic>).length : 0;
  final String scope = asString(p['scope']);
  return '${scope == 'all' || scope.isEmpty ? 'All apps' : '${words(scope)} app'} · ${cities == 0 ? 'every city' : '$cities ${cities == 1 ? 'city' : 'cities'}'}';
}

/// _PackRow is one pack in the list.
class _PackRow extends StatelessWidget {
  const _PackRow({required this.pack, required this.onOpen});

  /// pack is the list entry.
  final Map<String, dynamic> pack;

  /// onOpen opens it in the studio.
  final VoidCallback onOpen;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final String status = asString(pack['status']);
    final String festival = asString(pack['festival']);
    final String starts = asString(pack['starts_at']);
    final String ends = asString(pack['ends_at']);
    return InkWell(
      key: Key('open-theme-${pack['id']}'),
      onTap: onOpen,
      child: Padding(
        padding: EdgeInsets.symmetric(horizontal: hl.space.lg, vertical: hl.space.md),
        child: Row(children: <Widget>[
          Icon(Icons.palette_outlined, color: hl.colors.ink2),
          SizedBox(width: hl.space.md),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text('${asString(pack['name'])}${festival.isEmpty ? '' : ' · $festival'}', style: hl.type.label),
              SizedBox(height: hl.space.xs / 2),
              Text(
                '${packWhere(pack)} · priority ${asInt(pack['priority'])} · version ${asInt(pack['version'])}'
                '${starts.isEmpty && ends.isEmpty ? '' : ' · ${starts.isEmpty ? 'now' : formatWhen(starts)} → ${ends.isEmpty ? 'no end' : formatWhen(ends)}'}',
                style: hl.type.caption,
              ),
            ]),
          ),
          if (asString(pack['published_at']).isNotEmpty && status == 'published') ...<Widget>[
            Text('Published ${formatWhen(pack['published_at'])}', style: hl.type.caption),
            SizedBox(width: hl.space.md),
          ],
          Pill(text: words(status), colour: packStatusColour(context, status)),
          SizedBox(width: hl.space.sm),
          Icon(Icons.chevron_right, color: hl.colors.muted),
        ]),
      ),
    );
  }
}
