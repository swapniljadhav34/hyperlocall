// The Studio's start: it opens straight on the running app's Home for the Studio's city (the city
// chosen last on this device, else the one with the most shops), on that city's own copy when it
// has one. No list of pages first; "Pages" (when given) switches to another page.

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../ui.dart' show errorText;
import 'studio.dart';
import 'studio_live.dart';

/// StudioHome opens the Home page for the Studio's city in the editor.
class StudioHome extends StatefulWidget {
  /// Creates the start; [onPages], when given, shows a Pages button in the editor.
  const StudioHome({super.key, required this.session, this.onPages, this.openId});

  /// session is who is signed in.
  final Session session;

  /// onPages switches to another page (the phone app's page list).
  final VoidCallback? onPages;

  /// openId, when given, opens that page instead of Home.
  final String? openId;

  @override
  State<StudioHome> createState() => _StudioHomeState();
}

class _StudioHomeState extends State<StudioHome> {
  String? _id;
  Object? _error;

  @override
  void initState() {
    super.initState();
    _open();
  }

  @override
  void didUpdateWidget(StudioHome old) {
    super.didUpdateWidget(old);
    if (widget.openId != old.openId && widget.openId != null) {
      setState(() => _id = widget.openId);
    }
  }

  Future<void> _open() async {
    setState(() => _error = null);
    try {
      if (widget.openId != null) {
        setState(() => _id = widget.openId);
        return;
      }
      final List<Map<String, dynamic>> docs = asMapList((await widget.session.api.get('/v1/admin/studio/docs', query: <String, Object?>{'limit': 200}))['docs']);
      final Map<String, dynamic> home = docs.firstWhere(
        (Map<String, dynamic> d) => asString(d['slug']) == 'home' && asString(d['tenant_scope'], 'GLOBAL') == 'GLOBAL' && asString(d['status']) != 'ARCHIVED',
        orElse: () => docs.isEmpty ? <String, dynamic>{} : docs.first,
      );
      String id = asString(home['id']);
      // The city's own copy of Home, when it has one.
      try {
        final List<Map<String, dynamic>> cities = asMapList(
          (await widget.session.api.get('/v1/admin/studio/cities', query: <String, Object?>{'slug': 'home', 'scope': 'GLOBAL'}))['cities'],
        );
        final Map<String, dynamic>? city = pickStudioCity(cities);
        if (city != null) {
          studioSpot.value = spotOf(city);
          if (asString(city['copy_id']).isNotEmpty) {
            id = asString(city['copy_id']);
          }
        }
      } on Object {
        // An older server without city copies: open the main Home.
      }
      if (mounted) {
        setState(() => _id = id);
      }
    } on Object catch (e) {
      if (mounted) {
        setState(() => _error = e);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    if (_error != null) {
      return Center(
        child: Padding(
          padding: EdgeInsets.all(hl.space.xl),
          child: Column(mainAxisSize: MainAxisSize.min, children: <Widget>[
            Text(errorText(_error!), style: hl.type.body.copyWith(color: hl.colors.danger)),
            SizedBox(height: hl.space.md),
            FilledButton(onPressed: _open, child: const Text('Try again')),
          ]),
        ),
      );
    }
    if (_id == null) {
      return const Center(child: CircularProgressIndicator());
    }
    if (_id!.isEmpty) {
      return Center(child: Text('No Studio pages yet. Make one under Pages.', style: hl.type.body));
    }
    return StudioEditor(key: ValueKey<String>(_id!), session: widget.session, id: _id!, onPages: widget.onPages);
  }
}
