// Device tiers (MASTER_PROMPT 6.4): high phones get live 3D and real glass blur; mid phones get
// images and Lottie; low phones get images and short motion only. Decided once at start-up.

import 'dart:io' show Platform;

import 'package:device_info_plus/device_info_plus.dart';

/// DeviceTier is how much visual work this phone should do.
enum DeviceTier {
  /// high: 64-bit, 6 GB+ RAM. Live 3D and real blur.
  high,

  /// mid: images, Lottie and code motion; no live 3D, no real blur.
  mid,

  /// low: images only, shortest motion.
  low,
}

/// tierFromFacts decides a tier from facts about the phone (kept pure so it can be tested).
/// [ramMb] is total RAM in megabytes, [is64Bit] whether 64-bit apps run, [lowRamFlag] the
/// system's own "low RAM device" flag.
DeviceTier tierFromFacts({required int ramMb, required bool is64Bit, required bool lowRamFlag}) {
  if (lowRamFlag || ramMb > 0 && ramMb < 3500) {
    return DeviceTier.low;
  }
  if (is64Bit && ramMb >= 5600) {
    return DeviceTier.high; // marketed "6 GB" phones report a little under 6000 MB
  }
  return DeviceTier.mid;
}

/// detectDeviceTier reads the phone's facts. Any failure gives mid (safe for battery and looks).
Future<DeviceTier> detectDeviceTier() async {
  try {
    final DeviceInfoPlugin info = DeviceInfoPlugin();
    if (Platform.isAndroid) {
      final AndroidDeviceInfo a = await info.androidInfo;
      return tierFromFacts(ramMb: a.physicalRamSize, is64Bit: a.supported64BitAbis.isNotEmpty, lowRamFlag: a.isLowRamDevice);
    }
    if (Platform.isIOS) {
      final IosDeviceInfo i = await info.iosInfo;
      // machine is like "iPhone15,2"; iPhone 13 and later (iPhone14,x) have 4–6 GB and fast GPUs.
      final RegExpMatch? m = RegExp(r'iPhone(\d+),').firstMatch(i.utsname.machine);
      final int generation = m == null ? 0 : int.parse(m.group(1)!);
      return generation >= 14 ? DeviceTier.high : (generation >= 11 ? DeviceTier.mid : DeviceTier.low);
    }
  } on Object {
    return DeviceTier.mid;
  }
  return DeviceTier.mid;
}
