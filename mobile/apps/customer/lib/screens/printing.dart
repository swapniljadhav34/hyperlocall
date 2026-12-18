// Printing: choose PDF, JPG or PNG files, choose the pages of each PDF, the copies and the sides,
// add a note for the shop, then put the print job in the basket. The server counts the pages and
// sets the basket line's quantity (pages × copies); the price shown here is a guide and the bill
// always comes from the server at checkout. Files are private: only you and the shop printing your
// order can open them, and the server deletes them after the order is done.

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../ui/files.dart';
import '../state.dart';
import '../ui/common.dart';

/// printExtensions are the file types a shop can print (the server checks the real type too).
const List<String> printExtensions = <String>['pdf', 'jpg', 'jpeg', 'png'];

/// maxCopiesOnScreen is the highest copy count the stepper offers; the server's own limit (an admin
/// setting) may be lower, and its message is shown if so.
const int maxCopiesOnScreen = 99;

/// PickedPrintFile is a file chosen on the phone, ready to upload.
class PickedPrintFile {
  /// Creates a picked file.
  const PickedPrintFile({required this.bytes, required this.name});

  /// bytes are the file's contents.
  final List<int> bytes;

  /// name is the file name the phone gave it.
  final String name;
}

/// PrintFilePicker opens the phone's file chooser; tests replace it with a fake.
abstract class PrintFilePicker {
  /// pick returns the chosen files, or an empty list when the person cancels.
  Future<List<PickedPrintFile>> pick();
}

/// DevicePrintFilePicker uses the phone's own file chooser (PDF, JPG and PNG only).
class DevicePrintFilePicker implements PrintFilePicker {
  /// Creates the picker.
  const DevicePrintFilePicker();

  @override
  Future<List<PickedPrintFile>> pick() async {
    final List<PlatformFile> files = await FilePicker.pickFiles(type: FileType.custom, allowedExtensions: printExtensions);
    return <PickedPrintFile>[
      for (final PlatformFile f in files) PickedPrintFile(bytes: await f.readAsBytes(), name: f.name),
    ];
  }
}

/// printFilePickerProvider gives the file chooser (tests override it).
final Provider<PrintFilePicker> printFilePickerProvider = Provider<PrintFilePicker>((Ref ref) => const DevicePrintFilePicker());

/// _rangePart is one "a" or "a-b" piece of a page range (the same rule as the server).
final RegExp _rangePart = RegExp(r'^([0-9]{1,4})(?:-([0-9]{1,4}))?$');

/// countPages returns how many pages [range] (like "1-3,5") picks from a file of [total] pages, or
/// null when the range is not valid. An empty range is every page. It follows the server's rule, so
/// the page count on screen matches what the server will charge.
int? countPages(String range, int total) {
  final String spec = range.replaceAll(' ', '').trim();
  if (spec.isEmpty) {
    return total;
  }
  final Set<int> chosen = <int>{};
  for (final String part in spec.split(',')) {
    final RegExpMatch? m = _rangePart.firstMatch(part);
    if (m == null) {
      return null;
    }
    final int from = int.parse(m.group(1)!);
    final int to = m.group(2) == null ? from : int.parse(m.group(2)!);
    if (from < 1 || to < from || to > total) {
      return null;
    }
    for (int n = from; n <= to; n++) {
      if (!chosen.add(n)) {
        return null;
      }
    }
  }
  return chosen.length;
}

/// _UploadedFile is a file the server has accepted, with the page range typed for it.
class _UploadedFile {
  /// Creates the entry.
  _UploadedFile({required this.id, required this.name, required this.pages, required this.isPdf});

  /// id is the server's file id.
  final String id;

  /// name is the file name shown.
  final String name;

  /// pages is the server's page count (an image is one page).
  final int pages;

  /// isPdf is true for a PDF (only PDFs have a page range).
  final bool isPdf;

  /// range is the page range typed for this file ("" = every page).
  final TextEditingController range = TextEditingController();

  /// chosenPages is how many pages the range picks, or null when it is not valid.
  int? get chosenPages => countPages(range.text, pages);
}

/// PrintScreen builds a print job for one shop's print offer.
class PrintScreen extends ConsumerStatefulWidget {
  /// Creates the page for [productId] sold through [offerId].
  const PrintScreen({super.key, required this.productId, required this.offerId});

  /// productId is the print product (for example "Print A4 black & white").
  final String productId;

  /// offerId is the shop's offer for it.
  final String offerId;

  @override
  ConsumerState<PrintScreen> createState() => _PrintScreenState();
}

/// _PrintScreenState holds the files and the choices.
class _PrintScreenState extends ConsumerState<PrintScreen> {
  /// _load is the product page request (it names the shop, the seller and the price per page).
  late Future<Map<String, dynamic>> _load = _fetch();

  /// _files are the uploaded files, in print order.
  final List<_UploadedFile> _files = <_UploadedFile>[];

  /// _copies is how many copies of the whole job.
  int _copies = 1;

  /// _bothSides is true for double-sided printing.
  bool _bothSides = false;

  /// _note is the note for the shop (binding, stapling, colour of paper).
  final TextEditingController _note = TextEditingController();

  /// _uploading is true while files are being sent.
  bool _uploading = false;

  /// _busy is true while the job is being created.
  bool _busy = false;

  @override
  void dispose() {
    for (final _UploadedFile f in _files) {
      f.range.dispose();
    }
    _note.dispose();
    super.dispose();
  }

  /// _fetch reads the product near the chosen place (the same call as the product page).
  Future<Map<String, dynamic>> _fetch() {
    final Place? p = ref.read(placeProvider);
    return ref.read(apiProvider).get('/v1/products/${Uri.encodeComponent(widget.productId)}',
        query: p == null ? null : <String, Object?>{'lat': p.lat, 'lng': p.lng});
  }

  /// _addFiles lets the person choose files and uploads each one; the server counts the pages.
  Future<void> _addFiles() async {
    final List<PickedPrintFile> picked = await ref.read(printFilePickerProvider).pick();
    if (picked.isEmpty || !mounted) {
      return;
    }
    setState(() => _uploading = true);
    try {
      for (final PickedPrintFile f in picked) {
        try {
          final Map<String, dynamic> out = await ref.read(apiProvider).postForm('/v1/printing/files',
              fields: <String, String>{}, bytes: f.bytes, filename: f.name);
          if (!mounted) {
            return;
          }
          setState(() => _files.add(_UploadedFile(
              id: asString(out['id']),
              name: asString(out['file_name'], f.name),
              pages: asInt(out['pages'], 1),
              isPdf: asString(out['content_type']) == 'application/pdf')));
        } on ApiError catch (e) {
          if (mounted) {
            showHlToast(context, '${f.name}: ${e.message}', error: true);
          }
        }
      }
    } finally {
      if (mounted) {
        setState(() => _uploading = false);
      }
    }
  }

  /// _removeFile takes a file out of the job (the server deletes unused uploads by itself).
  void _removeFile(_UploadedFile f) {
    setState(() => _files.remove(f));
    f.range.dispose();
  }

  /// _pages is the page count of the job (one copy), or null when a range is not valid.
  int? get _pages {
    int total = 0;
    for (final _UploadedFile f in _files) {
      final int? n = f.chosenPages;
      if (n == null) {
        return null;
      }
      total += n;
    }
    return total;
  }

  /// _summary describes the job in the basket ("3 pages × 2 copies, both sides").
  String _summary(int pages, int copies) {
    final String p = pages == 1 ? tr('1 page') : tr('{n} pages', {'n': pages});
    final String c = copies == 1 ? tr('1 copy') : tr('{n} copies', {'n': copies});
    return '$p × $c, ${_bothSides ? tr('both sides') : tr('one side')}';
  }

  /// _addToBasket creates the job on the server and puts it in the basket with the server's counts.
  Future<void> _addToBasket(Map<String, dynamic> product, Offer offer) async {
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> job = await ref.read(apiProvider).post('/v1/printing/jobs', body: <String, dynamic>{
        'files': <Map<String, String>>[
          for (final _UploadedFile f in _files) <String, String>{'file_id': f.id, 'page_range': f.isPdf ? f.range.text.trim() : ''},
        ],
        'copies': _copies,
        'sides': _bothSides ? 'double' : 'single',
        'note': _note.text.trim(),
      });
      final int pages = asInt(job['pages']);
      final int copies = asInt(job['copies'], _copies);
      final BasketLine base = BasketLine.fromOffer(product, offer, asInt(job['billable_pages'], pages * copies));
      ref.read(basketProvider.notifier).set(BasketLine(
          offerId: base.offerId,
          productId: base.productId,
          name: base.name,
          unitLabel: base.unitLabel,
          storeId: base.storeId,
          storeName: base.storeName,
          sellerName: base.sellerName,
          pricePaise: base.pricePaise,
          qty: base.qty,
          maxPerOrder: base.maxPerOrder,
          imageId: base.imageId,
          printJobId: asString(job['id']),
          printSummary: _summary(pages, copies)));
      if (mounted) {
        showHlToast(context, tr('Print job added to your basket.'));
        context.push('/basket');
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    return Loaded<Map<String, dynamic>>(
      future: _load,
      onRetry: () => setState(() { _load = _fetch(); }),
      builder: (BuildContext c, Map<String, dynamic> out) => _page(c, out),
    );
  }

  /// _page draws the form once the product is loaded.
  Widget _page(BuildContext context, Map<String, dynamic> out) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic> product = asMap(out['product']);
    final List<Offer> offers = asMapList(out['offers']).map(Offer.fromJson).toList();
    final Offer? offer = offers.where((Offer o) => o.offerId == widget.offerId).firstOrNull ?? offers.firstOrNull;
    if (offer == null) {
      return PageFrame(
        title: tr('Print'),
        routeName: 'print',
        serviceKey: 'printing',
        body: Center(child: StateMessage(lottieKey: 'cust.browse.no_stores_nearby', title: tr('No print shop near you offers this right now.'))),
      );
    }
    final bool alreadyInBasket = ref.watch(basketProvider.select((List<BasketLine> b) => b.any((BasketLine l) => l.offerId == offer.offerId)));
    final int? pages = _pages;
    final String? reason = _uploading
        ? tr('Uploading your files…')
        : (_files.isEmpty ? tr('Choose at least one file') : (pages == null ? tr('Fix the page range') : (!offer.inStock ? tr('This shop is not printing right now') : null)));
    final int guidePaise = (pages ?? 0) * _copies * offer.pricePaise;

    return PageFrame(
      title: asString(product['name'], tr('Print')),
      routeName: 'print',
      serviceKey: 'printing',
      tagline: tr('Upload, choose paper, collect or get it delivered'),
      bottom: PrimaryPill(
        label: pages == null || pages == 0 ? tr('Add to basket') : tr('Add to basket · about {amount}', {'amount': formatRupees(guidePaise)}),
        phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
        disabledReason: reason,
        onPressed: reason != null || _busy ? null : () => _addToBasket(product, offer),
      ),
      body: ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
        SlotView(slotKey: 'slot:services:top_banner', slotContext: const <String, dynamic>{'service_key': 'printing'}, padding: EdgeInsets.only(bottom: t.space.md)),
        Center(child: HlLottie(catalogueKey: _uploading ? 'cust.print.uploading' : 'cust.print.printing', size: 120)),
        Text(offer.storeName, style: t.type.title),
        SellerLine(seller: offer.sellerName),
        Text(tr('{amount} a page · {product}', {'amount': formatRupees(offer.pricePaise), 'product': asString(product['unit_label'])}), style: t.type.body),
        SizedBox(height: t.space.lg),
        Text(tr('Files'), style: t.type.heading),
        SizedBox(height: t.space.sm),
        for (final _UploadedFile f in _files) _fileRow(t, f),
        SecondaryButton(
          label: _files.isEmpty ? tr('Choose PDF, JPG or PNG') : tr('Add more files'),
          icon: FluentIcons.arrow_upload_24_regular,
          onPressed: _uploading ? null : _addFiles,
        ),
        SizedBox(height: t.space.lg),
        Text(tr('Copies'), style: t.type.heading),
        SizedBox(height: t.space.sm),
        Row(children: <Widget>[
          HlIconButton(icon: FluentIcons.subtract_24_regular, label: tr('One copy less'), filled: false, onPressed: _copies > 1 ? () => setState(() => _copies--) : null),
          SizedBox(width: t.space.md),
          Text('$_copies', style: t.type.title),
          SizedBox(width: t.space.md),
          HlIconButton(icon: FluentIcons.add_24_regular, label: tr('One copy more'), filled: false, onPressed: _copies < maxCopiesOnScreen ? () => setState(() => _copies++) : null),
        ]),
        SizedBox(height: t.space.lg),
        Text(tr('Sides'), style: t.type.heading),
        SizedBox(height: t.space.sm),
        SegmentTabs(labels: <String>[tr('One side'), tr('Both sides')], index: _bothSides ? 1 : 0, onChanged: (int i) => setState(() => _bothSides = i == 1)),
        SizedBox(height: t.space.lg),
        Text(tr('Note for the shop'), style: t.type.heading),
        TextField(
          controller: _note,
          maxLength: 300,
          maxLines: 3,
          minLines: 1,
          decoration: InputDecoration(hintText: tr('Optional: staple, spiral binding, paper colour')),
        ),
        if (pages != null && pages > 0)
          Text(tr('{copies}. The shop charges by the pages printed; the final bill is shown at checkout.', {'copies': _summary(pages, _copies)}), style: t.type.caption),
        if (alreadyInBasket)
          Padding(
            padding: EdgeInsets.only(top: t.space.sm),
            child: Text(tr('This replaces the print job from this shop that is already in your basket.'), style: t.type.caption),
          ),
        SizedBox(height: t.space.md),
        Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
          Icon(FluentIcons.lock_closed_24_regular, size: 18, color: t.colors.ink2),
          SizedBox(width: t.space.sm),
          Expanded(
            child: Text(tr('Your files are private. Only you and the shop printing your order can open them, and they are deleted after the order is done.'),
                style: t.type.caption),
          ),
        ]),
      ]),
    );
  }

  /// _fileRow shows one uploaded file with its page count, its page range (PDFs) and Remove.
  Widget _fileRow(HlThemeData t, _UploadedFile f) {
    final bool bad = f.chosenPages == null;
    return Padding(
      padding: EdgeInsets.only(bottom: t.space.md),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        Row(children: <Widget>[
          Icon(f.isPdf ? FluentIcons.document_pdf_24_regular : FluentIcons.image_24_regular, color: t.colors.ink2),
          SizedBox(width: t.space.sm),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text(f.name, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.label),
              Text(f.pages == 1 ? tr('1 page') : '${f.pages} pages', style: t.type.caption),
            ]),
          ),
          SecondaryButton(label: tr('Remove'), compact: true, onPressed: () => _removeFile(f)),
        ]),
        if (f.isPdf && f.pages > 1)
          TextField(
            controller: f.range,
            keyboardType: TextInputType.text,
            inputFormatters: <TextInputFormatter>[FilteringTextInputFormatter.allow(RegExp(r'[0-9,\- ]')), LengthLimitingTextInputFormatter(60)],
            onChanged: (_) => setState(() {}),
            decoration: InputDecoration(
              hintText: tr('Pages: all (1–{pages}), or like 1-3,5', {'pages': f.pages}),
              errorText: bad ? tr('Write pages like 1-3,5, between 1 and {pages}, each once', {'pages': f.pages}) : null,
            ),
          ),
      ]),
    );
  }
}

/// showPrintJob shows a print job as the shop will see it: each file, its pages and range, with a
/// way to save a copy of the file.
Future<void> showPrintJob(BuildContext context, WidgetRef ref, String jobId) => showHlSheet<void>(context, builder: (BuildContext c) {
      final HlThemeData t = c.hl;
      return SizedBox(
        height: MediaQuery.sizeOf(c).height * 0.6,
        child: Loaded<Map<String, dynamic>>(
          future: ref.read(apiProvider).get('/v1/printing/jobs/${Uri.encodeComponent(jobId)}'),
          onRetry: () {},
          builder: (BuildContext _, Map<String, dynamic> j) {
            final List<Map<String, dynamic>> files = asMapList(j['files']);
            return ListView(padding: const EdgeInsets.all(20), children: <Widget>[
              Row(children: <Widget>[
                Expanded(child: Text(tr('Your print job'), style: t.type.title)),
                const MascotView(pose: MascotPose.printingStore, size: 60, motion: MascotMotion.popIn),
              ]),
              Text(tr('{copies} copies · {sides} · {pages} pages to print', {
                'copies': asInt(j['copies']),
                'sides': asString(j['sides']) == 'double' ? tr('both sides') : tr('one side'),
                'pages': asInt(j['billable_pages']),
              }), style: t.type.caption),
              const SizedBox(height: 12),
              for (final Map<String, dynamic> f in files)
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  leading: Icon(asString(f['content_type']).contains('pdf') ? FluentIcons.document_pdf_24_regular : FluentIcons.image_24_regular, color: ctaEnd),
                  title: Text(asString(f['file_name']), style: t.type.label),
                  subtitle: Text(<String>[
                    tr('{n} pages', {'n': asInt(f['pages'])}),
                    if (asString(f['page_range']).isNotEmpty) tr('pages {range}', {'range': asString(f['page_range'])}),
                  ].join(' · '), style: t.type.caption),
                  trailing: (f['available'] as bool? ?? true)
                      ? HlIconButton(
                          icon: FluentIcons.arrow_download_24_regular,
                          label: tr('Save a copy'),
                          filled: false,
                          onPressed: () => downloadToFiles(c, ref,
                              path: '/v1/printing/files/${Uri.encodeComponent(asString(f['id']))}',
                              name: safeFileName(asString(f['file_name'], 'print')),
                              mimeType: asString(f['content_type'], 'application/octet-stream')),
                        )
                      : null,
                ),
            ]);
          },
        ),
      );
    });
