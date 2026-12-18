// The pilot's location: read from the phone only while the pilot is on duty or carrying an order,
// with Android's visible "sharing your location" notification, and sent to the server (over the live
// socket when it is up, otherwise over HTTP). Updates are spaced out to save battery and data.

import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:geolocator/geolocator.dart';
import 'package:hl_kit/hl_kit.dart';

/// LocationAccess is whether the app may read the location.
enum LocationAccess {
  /// granted: the location can be read.
  granted,

  /// denied: the person said no this time (the app may ask again).
  denied,

  /// deniedForever: only the phone's settings can allow it now.
  deniedForever,

  /// serviceOff: the phone's location is switched off.
  serviceOff,
}

/// LocationFix is one reading of the phone's position.
class LocationFix {
  /// Creates a fix.
  const LocationFix({required this.lat, required this.lng, this.accuracyM = 0, this.speedMS = 0, this.heading = 0, this.mocked = false});

  /// lat and lng are the position in degrees.
  final double lat;

  /// lng is the longitude in degrees.
  final double lng;

  /// accuracyM is the phone's accuracy estimate in metres.
  final double accuracyM;

  /// speedMS is the speed in metres per second.
  final double speedMS;

  /// heading is the direction in degrees from north.
  final double heading;

  /// mocked is Android's flag for a position from a fake-location app (the server records it).
  final bool mocked;

  /// toJson is the server's location body.
  Map<String, dynamic> toJson() =>
      <String, dynamic>{'lat': lat, 'lng': lng, 'accuracy_m': accuracyM, 'speed_ms': speedMS, 'heading': heading, 'mocked': mocked};
}

/// LocationSource reads the phone's position; tests replace it with a fake.
abstract class LocationSource {
  /// ensureAccess asks for permission when needed and says whether the location can be read.
  Future<LocationAccess> ensureAccess();

  /// current reads the position once (null when it cannot be read).
  Future<LocationFix?> current();

  /// watch reports the position as the pilot moves.
  Stream<LocationFix> watch();

  /// openSettings opens the phone's settings for this app.
  Future<void> openSettings();
}

/// GeoLocationSource uses the phone's location service.
class GeoLocationSource implements LocationSource {
  /// Creates the source.
  GeoLocationSource();

  @override
  Future<LocationAccess> ensureAccess() async {
    if (!await Geolocator.isLocationServiceEnabled()) {
      return LocationAccess.serviceOff;
    }
    LocationPermission p = await Geolocator.checkPermission();
    if (p == LocationPermission.denied) {
      p = await Geolocator.requestPermission();
    }
    return switch (p) {
      LocationPermission.always || LocationPermission.whileInUse => LocationAccess.granted,
      LocationPermission.deniedForever => LocationAccess.deniedForever,
      _ => LocationAccess.denied,
    };
  }

  @override
  Future<LocationFix?> current() async {
    try {
      final Position p = await Geolocator.getCurrentPosition(locationSettings: const LocationSettings(accuracy: LocationAccuracy.high, timeLimit: Duration(seconds: 15)));
      return _fix(p);
    } on Object {
      return null;
    }
  }

  @override
  Stream<LocationFix> watch() => Geolocator.getPositionStream(locationSettings: _settings()).map(_fix);

  @override
  Future<void> openSettings() async {
    await Geolocator.openAppSettings();
  }

  /// _settings asks for a new position after 20 metres of movement; on Android a visible
  /// notification says the location is being shared, as the law and the pilot expect.
  LocationSettings _settings() {
    if (defaultTargetPlatform == TargetPlatform.android) {
      return AndroidSettings(
        accuracy: LocationAccuracy.high,
        distanceFilter: 20,
        intervalDuration: const Duration(seconds: 5),
        foregroundNotificationConfig: ForegroundNotificationConfig(
          notificationTitle: tr('HyperLocall Pilot is using your location'),
          notificationText: tr('Only while you are on duty or carrying an order.'),
        ),
      );
    }
    if (defaultTargetPlatform == TargetPlatform.iOS) {
      return AppleSettings(
        accuracy: LocationAccuracy.high,
        distanceFilter: 20,
        activityType: ActivityType.otherNavigation,
        pauseLocationUpdatesAutomatically: true,
        showBackgroundLocationIndicator: true,
      );
    }
    return const LocationSettings(accuracy: LocationAccuracy.high, distanceFilter: 20);
  }

  /// _fix turns a plugin position into a LocationFix.
  LocationFix _fix(Position p) =>
      LocationFix(lat: p.latitude, lng: p.longitude, accuracyM: p.accuracy, speedMS: p.speed < 0 ? 0 : p.speed, heading: p.heading < 0 ? 0 : p.heading, mocked: p.isMocked);
}

/// LocationSharer sends the pilot's position to the server while sharing is on.
class LocationSharer {
  /// Creates the sharer.
  LocationSharer({required this.source, required this.services});

  /// source reads the phone's position.
  final LocationSource source;

  /// services carry the API and the live socket.
  final HlServices services;

  /// minGap is the shortest time between two sends (battery and data).
  static const Duration minGap = Duration(seconds: 5);

  /// _sub is the position subscription while sharing.
  StreamSubscription<LocationFix>? _sub;

  /// _lastSent is when the last position went to the server.
  DateTime? _lastSent;

  /// _wanted is true between start and stop.
  bool _wanted = false;

  /// _starting is true while the first permission question is open.
  bool _starting = false;

  /// _asked is true once the permission was asked for in this run (asked at most once, so a
  /// pilot who said no is not asked again on every refresh).
  bool _asked = false;

  /// sharing is true while positions are being sent.
  bool get sharing => _sub != null;

  /// start begins sharing (does nothing when already sharing). The pilot may already be on duty
  /// when the app opens, before location was allowed: the position stream then fails, so a failed
  /// or ended stream is dropped and the next start (the shell calls it on every refresh) tries again.
  void start() {
    _wanted = true;
    if (_sub != null || _starting) {
      return;
    }
    _starting = true;
    final Future<void> ready = _asked ? Future<void>.value() : source.ensureAccess().then((LocationAccess _) {}, onError: (Object _) {});
    _asked = true;
    ready.whenComplete(() {
      _starting = false;
      if (!_wanted || _sub != null) {
        return;
      }
      _sub = source.watch().listen(
        (LocationFix f) => _send(f),
        onError: (Object _) {
          _sub?.cancel();
          _sub = null;
        },
        onDone: () => _sub = null,
      );
    });
  }

  /// stop ends sharing.
  Future<void> stop() async {
    _wanted = false;
    await _sub?.cancel();
    _sub = null;
  }

  /// sendNow reads the position and sends it over HTTP, waiting for the answer. Used right before
  /// a delivery, which the server allows only at the door. Returns false when it could not be sent.
  Future<bool> sendNow() async {
    final LocationFix? f = await source.current();
    if (f == null) {
      return false;
    }
    try {
      await services.api.post('/v1/pilot/location', body: f.toJson());
      _lastSent = DateTime.now();
      return true;
    } on ApiError {
      return false;
    }
  }

  /// _send sends one position, at most once per [minGap].
  Future<void> _send(LocationFix f) async {
    final DateTime now = DateTime.now();
    if (_lastSent != null && now.difference(_lastSent!) < minGap) {
      return;
    }
    _lastSent = now;
    if (services.stream.isConnected) {
      services.stream.sendLocation(f.toJson());
      return;
    }
    try {
      await services.api.post('/v1/pilot/location', body: f.toJson());
    } on ApiError {
      // A missed position is fine: the next one follows in seconds.
    }
  }
}
