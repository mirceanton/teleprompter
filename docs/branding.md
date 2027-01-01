# Forward logo

Remote Teleprompter uses **Forward**, a custom inclined lowercase `tp` ligature, in cream (`#DCDDA8`). The icon background is dark green (`#172923`).

![Forward app icon](../static/brand/app-icon.png)

## Assets

- [Transparent logo](../static/brand/forward-cream.png) — 256 × 256 PNG, used on the landing page and controller header.
- [Master logo](../.img/forward-cream-1024.png) — 1024 × 1024 transparent PNG.
- [App icon](../static/brand/app-icon.png) — 512 × 512 PNG with an opaque dark background.
- [Apple touch icon](../static/brand/apple-touch-icon.png) — 180 × 180 PNG.
- [Browser favicon](../static/brand/favicon.ico) — 16, 32, and 48 pixel images.

Use the transparent cream mark on dark surfaces. Use the dark-backed app icon on light backgrounds, including the repository README. Preserve the square canvas and its clear space; do not stretch the mark.

The Go binary embeds `static/` and serves these files from `/static/brand/`. Absolute asset paths work on both root-level and session-scoped pages. The shared page template provides browser and touch icons on every page.
