// Print jobs on an order (Printing). The shop sees each job's files, the pages chosen in each file,
// the copies, the sides and the customer's note, and sends a file to the phone's print dialog
// (which can also save or share it to a computer). Files are private: the server lets only the
// shop of an open order read them, and deletes them after the order is done.

import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:pdf/pdf.dart';
import 'package:pdf/widgets.dart' as pw;
import 'package:printing/printing.dart';

import '../state.dart';

/// PrintSender hands a file to the phone's print dialog; tests replace it with a fake.
abstract class PrintSender {
  /// send opens the print dialog for [bytes] (a PDF, JPG or PNG called [name]).
  Future<void> send(List<int> bytes, {required String name, required String contentType});
}

/// SystemPrintSender uses the phone's own print dialog. A photo is placed on one A4 page first,
/// because the print dialog takes PDFs.
class SystemPrintSender implements PrintSender {
  /// Creates the sender.
  const SystemPrintSender();

  @override
  Future<void> send(List<int> bytes, {required String name, required String contentType}) async {
    final Uint8List data = Uint8List.fromList(bytes);
    if (contentType == 'application/pdf') {
      await Printing.layoutPdf(name: name, onLayout: (PdfPageFormat _) async => data);
      return;
    }
    final pw.Document doc = pw.Document();
    final pw.MemoryImage image = pw.MemoryImage(data);
    doc.addPage(pw.Page(pageFormat: PdfPageFormat.a4, build: (pw.Context c) => pw.Center(child: pw.Image(image, fit: pw.BoxFit.contain))));
    await Printing.layoutPdf(name: name, onLayout: (PdfPageFormat _) => doc.save());
  }
}

/// printSenderProvider gives the print dialog (tests override it).
final Provider<PrintSender> printSenderProvider = Provider<PrintSender>((Ref ref) => const SystemPrintSender());

/// PrintJobsSection lists an order's print jobs; it shows nothing for an order without any.
class PrintJobsSection extends ConsumerStatefulWidget {
  /// Creates the section for [orderId].
  const PrintJobsSection({super.key, required this.orderId});

  /// orderId is the order.
  final String orderId;

  @override
  ConsumerState<PrintJobsSection> createState() => _PrintJobsSectionState();
}

/// _PrintJobsSectionState loads the jobs and prints files.
class _PrintJobsSectionState extends ConsumerState<PrintJobsSection> {
  /// _jobs is the print jobs request.
  late Future<List<Map<String, dynamic>>> _jobs = _fetch();

  /// _printing is the id of the file being fetched for printing ("" = none).
  String _printing = '';

  /// _fetch reads the order's print jobs.
  Future<List<Map<String, dynamic>>> _fetch() =>
      ref.read(apiProvider).getList('/v1/partner/orders/${Uri.encodeComponent(widget.orderId)}/print-jobs', 'print_jobs');

  /// _print downloads one file and opens the print dialog.
  Future<void> _print(Map<String, dynamic> file) async {
    final String id = asString(file['id']);
    setState(() => _printing = id);
    try {
      final List<int> bytes = await ref.read(apiProvider).getBytes('/v1/partner/print-files/${Uri.encodeComponent(id)}');
      await ref.read(printSenderProvider).send(bytes, name: asString(file['file_name'], 'print'), contentType: asString(file['content_type']));
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _printing = '');
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return FutureBuilder<List<Map<String, dynamic>>>(
      future: _jobs,
      builder: (BuildContext c, AsyncSnapshot<List<Map<String, dynamic>>> snap) {
        if (snap.hasError) {
          return Padding(
            padding: EdgeInsets.only(top: t.space.md),
            child: Row(children: <Widget>[
              Expanded(child: Text(tr('Could not load the print files.'), style: t.type.caption)),
              SecondaryButton(label: tr('Try again'), compact: true, onPressed: () => setState(() { _jobs = _fetch(); })),
            ]),
          );
        }
        final List<Map<String, dynamic>> jobs = snap.data ?? <Map<String, dynamic>>[];
        if (jobs.isEmpty) {
          return const SizedBox.shrink();
        }
        return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          SizedBox(height: t.space.lg),
          Text(jobs.length == 1 ? tr('Print job') : tr('{n} print jobs', {'n': jobs.length}), style: t.type.heading),
          for (final Map<String, dynamic> j in jobs) _job(t, j),
        ]);
      },
    );
  }

  /// _job shows one print job and its files.
  Widget _job(HlThemeData t, Map<String, dynamic> j) {
    final int copies = asInt(j['copies'], 1);
    final String note = asString(j['note']);
    return Padding(
      padding: EdgeInsets.only(top: t.space.sm),
      child: HlCard(
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
          Text(tr('{pages} pages × {copies} copies · {sides}', {'pages': asInt(j['pages']), 'copies': copies, 'sides': asString(j['sides']) == 'double' ? tr('both sides') : tr('one side')}),
              style: t.type.label),
          Text(tr('{n} pages to print in all', {'n': asInt(j['billable_pages'])}), style: t.type.caption),
          if (note.isNotEmpty) Text(tr('Note: {note}', {'note': note}), style: t.type.body),
          for (final Map<String, dynamic> f in asMapList(j['files'])) _file(t, f),
        ]),
      ),
    );
  }

  /// _file shows one file with the pages to print and a Print button.
  Widget _file(HlThemeData t, Map<String, dynamic> f) {
    final String range = asString(f['page_range']);
    final int pages = asInt(f['pages'], 1);
    final bool available = f['available'] != false;
    final String id = asString(f['id']);
    return Padding(
      padding: EdgeInsets.only(top: t.space.sm),
      child: Row(children: <Widget>[
        Icon(asString(f['content_type']) == 'application/pdf' ? FluentIcons.document_pdf_24_regular : FluentIcons.image_24_regular, color: t.colors.ink2),
        SizedBox(width: t.space.sm),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text(asString(f['file_name']), maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.label),
            Text(range.isEmpty ? tr('All {n} pages', {'n': pages}) : tr('Pages {range} only (set them in the print dialog)', {'range': range}), style: t.type.caption),
          ]),
        ),
        if (available)
          SecondaryButton(label: _printing == id ? tr('Opening…') : tr('Print'), compact: true, icon: FluentIcons.print_24_regular, onPressed: _printing.isEmpty ? () => _print(f) : null)
        else
          Text(tr('File deleted'), style: t.type.caption),
      ]),
    );
  }
}
