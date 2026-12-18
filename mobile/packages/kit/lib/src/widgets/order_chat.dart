// The order chat, shared by the Customer and Pilot apps. Messages go through the server, which hides
// phone numbers, so neither side ever sees the other's number. The chat closes when the order ends.

import 'package:flutter/material.dart';
import 'package:fluentui_system_icons/fluentui_system_icons.dart';

import '../api/api_client.dart';
import '../theme/hl_theme.dart';
import 'buttons.dart';
import 'controls.dart';
import 'states.dart';
import '../i18n/strings.dart';

/// OrderChatSheet is the chat of one order, shown in a bottom sheet.
class OrderChatSheet extends StatefulWidget {
  /// Creates the chat.
  const OrderChatSheet({super.key, required this.api, required this.orderId, required this.me, this.quickReplies = const <String>[]});

  /// api calls the server.
  final HlApi api;

  /// orderId is the order the chat belongs to.
  final String orderId;

  /// me is the sender role of this app ("customer" or "pilot"); those messages sit on the right.
  final String me;

  /// quickReplies are one-tap messages.
  final List<String> quickReplies;

  @override
  State<OrderChatSheet> createState() => _OrderChatSheetState();
}

/// _OrderChatSheetState loads and sends messages.
class _OrderChatSheetState extends State<OrderChatSheet> {
  /// _messages are the chat so far.
  List<Map<String, dynamic>> _messages = <Map<String, dynamic>>[];

  /// _text is the message being typed.
  final TextEditingController _text = TextEditingController();

  /// _path is the chat's server address.
  String get _path => '/v1/orders/${Uri.encodeComponent(widget.orderId)}/chat';

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _text.dispose();
    super.dispose();
  }

  /// _load reads the chat.
  Future<void> _load() async {
    try {
      final List<Map<String, dynamic>> list = await widget.api.getList(_path, 'messages');
      if (mounted) {
        setState(() => _messages = list);
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _send posts the message and reloads the chat.
  Future<void> _send(String body) async {
    final String clean = body.trim();
    if (clean.isEmpty) {
      return;
    }
    _text.clear();
    try {
      await widget.api.post(_path, body: <String, dynamic>{'body': clean});
      await _load();
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return SizedBox(
      height: MediaQuery.sizeOf(context).height * 0.6,
      child: Column(children: <Widget>[
        Padding(padding: EdgeInsets.all(t.space.lg), child: Text(tr('Messages'), style: t.type.heading)),
        if (widget.quickReplies.isNotEmpty)
          Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
            for (final String q in widget.quickReplies) HlChip(label: q, selected: false, onTap: () => _send(q)),
          ]),
        Expanded(
          child: ListView(padding: EdgeInsets.all(t.space.lg), children: <Widget>[
            for (final Map<String, dynamic> m in _messages)
              Align(
                alignment: asString(m['from']) == widget.me ? Alignment.centerRight : Alignment.centerLeft,
                child: Container(
                  margin: EdgeInsets.only(bottom: t.space.sm),
                  padding: EdgeInsets.symmetric(horizontal: t.space.md, vertical: t.space.sm),
                  decoration: BoxDecoration(
                    color: asString(m['from']) == widget.me ? t.colors.tint(t.colors.accent, 0.2) : t.colors.recess,
                    borderRadius: BorderRadius.circular(t.radius.md),
                  ),
                  child: Text(asString(m['body']), style: t.type.body),
                ),
              ),
          ]),
        ),
        Padding(
          padding: EdgeInsets.all(t.space.md),
          child: Row(children: <Widget>[
            Expanded(
              child: Container(
                padding: EdgeInsets.symmetric(horizontal: t.space.lg),
                decoration: BoxDecoration(color: t.colors.surface, borderRadius: BorderRadius.circular(t.radius.pill), border: Border.all(color: t.colors.hairline)),
                child: TextField(
                  controller: _text,
                  maxLength: 500,
                  style: t.type.body,
                  textInputAction: TextInputAction.send,
                  onSubmitted: _send,
                  decoration: InputDecoration(border: InputBorder.none, hintText: tr('Message'), counterText: ''),
                ),
              ),
            ),
            SizedBox(width: t.space.sm),
            HlIconButton(icon: FluentIcons.send_24_filled, label: tr('Send'), onPressed: () => _send(_text.text)),
          ]),
        ),
      ]),
    );
  }
}
