// Moves only the mascot's purple pixels (helmet, collar, cuffs, shorts, shoes) to a target hue,
// keeping their lightness and saturation; every other pixel (face, white shirt, boxes, products)
// is drawn untouched. uAmount 0 draws the pose as it is.
#version 460 core
#include <flutter/runtime_effect.glsl>

uniform vec2 uSize;
uniform float uTargetHue;   // 0..1
uniform float uAmount;      // 0..1
uniform sampler2D uImage;

out vec4 fragColor;

vec3 rgb2hsv(vec3 c) {
  vec4 K = vec4(0.0, -1.0 / 3.0, 2.0 / 3.0, -1.0);
  vec4 p = mix(vec4(c.bg, K.wz), vec4(c.gb, K.xy), step(c.b, c.g));
  vec4 q = mix(vec4(p.xyw, c.r), vec4(c.r, p.yzx), step(p.x, c.r));
  float d = q.x - min(q.w, q.y);
  float e = 1.0e-10;
  return vec3(abs(q.z + (q.w - q.y) / (6.0 * d + e)), d / (q.x + e), q.x);
}

vec3 hsv2rgb(vec3 c) {
  vec4 K = vec4(1.0, 2.0 / 3.0, 1.0 / 3.0, 3.0);
  vec3 p = abs(fract(c.xxx + K.xyz) * 6.0 - K.www);
  return c.z * mix(K.xxx, clamp(p - K.xxx, 0.0, 1.0), c.y);
}

void main() {
  vec2 uv = FlutterFragCoord().xy / uSize;
  vec4 px = texture(uImage, uv);
  if (px.a <= 0.0 || uAmount <= 0.0) {
    fragColor = px;
    return;
  }
  vec3 rgb = px.rgb / px.a;            // un-premultiply
  vec3 hsv = rgb2hsv(rgb);
  // The mascot purple sits around hue 0.72-0.80 (260-290 degrees) with clear saturation.
  float band = smoothstep(0.66, 0.70, hsv.x) * (1.0 - smoothstep(0.83, 0.87, hsv.x));
  float sat = smoothstep(0.18, 0.30, hsv.y);
  float w = band * sat * uAmount;
  vec3 moved = hsv2rgb(vec3(uTargetHue, hsv.y, hsv.z));
  vec3 outRgb = mix(rgb, moved, w);
  fragColor = vec4(outRgb * px.a, px.a);
}
