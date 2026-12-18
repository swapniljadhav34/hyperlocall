# HyperLocall: rules for Claude

## UI: new design only, in every app, on every edit

The owner has said this many times: **no old screens, old buttons or old widgets anywhere**.
This applies to the customer, partner, pilot and admin apps and the shared kit (`mobile/`).

- Use only the new design: the brand gradient header (#1F8BE0 → #6D3BE6), white cards with
  lavender borders, glass tiles, mascot poses, Fluent icons (`FluentIcons.*`).
- Never add or keep the old look: the dark "studio" surfaces (`t.colors.studio`, `onStudio`,
  `PageFrame`/`HlPage` with `dark: true`, dark `HlCard`), `GlassCard`, `Glyph3D`, Lottie placeholders,
  or Material `Icons.*`.
- When an edit touches a screen that still has old pieces, replace them in the same edit.
- Before finishing any UI change, search the touched and new files for `Icons.`, `onStudio`,
  `colors.studio`, `GlassCard`, `Glyph3D` and `dark: true`, and fix every hit.
- The buy/checkout button gradient #6B00BE → #5125D3 stays as it is (locked).
- Layouts may follow the reference apps, but never copy their logos, art, photos, text or unique
  features. The owner's own art in `muscket/` may be used.

## Working style

- Do not keep apologising. Fix the problem, say plainly what was wrong and what changed.
- Never claim something is done or works without checking it; say what was not checked.
