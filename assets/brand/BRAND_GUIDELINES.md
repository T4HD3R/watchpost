# Watchpost — Brand & Logo Guidelines

## 1. The Mark ("Meridian Vault")

- **Concept**: Opposing 45°-chamfered bastion walls (`PathSandbox` & `SSRFPolicy` security boundaries) frame a clean 45° diagonal streaming pass (`O(1)` streaming) around a centered diamond CAS artifact core.
- **Lockups & Master Files** (all vector SVGs, zero live `<text>`, zero filters):
  - **Horizontal lockups** (primary for headers, README, docs): `watchpost-lockup-light.svg`, `watchpost-lockup-dark.svg`, `watchpost-lockup-black.svg`, `watchpost-lockup-white.svg`
  - **Stacked lockups** (square cards, posters, social): `watchpost-stacked-light.svg`, `watchpost-stacked-dark.svg`
  - **Symbol only** (avatars, badges, hero marks): `watchpost-mark.svg`, `watchpost-mark-dark.svg`, `watchpost-mark-black.svg`, `watchpost-mark-white.svg`
  - **Small-size optical cut & App Icon** (16–24 px favicons, sidebar icons, PWA tiles): `watchpost-mark-small.svg`, `watchpost-app-icon.svg`
  - **Wordmark only**: `watchpost-wordmark-light.svg`, `watchpost-wordmark-dark.svg`

## 2. Clear Space

Maintain a clear zone of at least **1 × `d`** around every side of the mark or lockup, where `d` is the height of the central diamond core (or equivalently, the `x`-height of the lowercase `o` in the wordmark). Never crowd the logo with rules, badges, or container borders.

## 3. Minimum Sizes

| Variant | Screen Minimum | Print Minimum | Notes |
| :--- | :--- | :--- | :--- |
| Horizontal lockup | `120 px` wide | `28 mm` wide | Below 120 px, switch to the symbol or app icon. |
| Stacked lockup | `96 px` wide | `22 mm` wide | Preserve centered balance. |
| Standard symbol | `24 px` square | `8 mm` square | Use `watchpost-mark.svg` / `-dark.svg`. |
| Small-size cut / App icon | `16 px` square | `6 mm` square | Use `watchpost-app-icon.svg` or `watchpost-mark-small.svg` (widened 45° diagonal stream channel for pixel legibility). |

## 4. Brand Palette

Colors align directly with Watchpost's semantic UI design tokens (`web/src/styles/tokens.css`):

| Role | Name | HEX | OKLCH | RGB | Usage |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **Primary (Light)** | Deep Spruce Teal | `#186066` | `oklch(0.45 0.069 192)` | `24, 96, 102` | Symbol & app-icon tile on light surfaces |
| **Primary (Dark)** | Luminous Spruce Teal | `#57B2B8` | `oklch(0.70 0.098 192)` | `87, 178, 184` | Symbol on dark surfaces (`#0F1617`–`#162224`) |
| **Ink (Light)** | Cool Spruce Ink | `#121E20` | `oklch(0.185 0.01 200)` | `18, 30, 32` | Wordmark on light surfaces |
| **Ink (Dark)** | Crisp Mist White | `#F0F6F6` | `oklch(0.945 0.005 195)` | `240, 246, 246` | Wordmark on dark surfaces |
| **Monochrome** | Black / White | `#111111` / `#FFFFFF` | — | — | Print, embossing, single-color overlays |

**Approved background pairings**:
- Light surfaces (`#FFFFFF`, `#F6F8F8`): `watchpost-lockup-light.svg` or `watchpost-mark.svg`
- Dark surfaces (`#0F1617`, `#111A1C`, `#182426`): `watchpost-lockup-dark.svg` or `watchpost-mark-dark.svg`
- Photos or busy surfaces: `watchpost-app-icon.svg`, or `watchpost-lockup-white.svg` / `watchpost-lockup-black.svg` over a high-contrast scrim

## 5. Wordmark Typography

- **Typeface**: **Montserrat** SemiBold (`600`), designed by Julieta Ulanovsky and licensed under the **SIL Open Font License 1.1** (100% open-source, commercial-use geometric sans-serif alternative to Gotham).
- **Outlined Master Geometry**: The `Watchpost` wordmark in all SVG lockups is converted to compact Bézier paths (`Qu2Cu`) with calibrated per-pair optical kerning (1000 UPM net adjustments on top of `+0.008em` tracking: `Wa -109`, `at -2`, `tc -18`, `ch -1`, `hp +2`, `po -10`, `os -12`, `st -8`) so rendering is identical across every OS, browser, and renderer with zero font dependency.
- **Companion Brand Typefaces**:
  - Docs & marketing headings: `Montserrat` (`600` / `700`)
  - Console UI body: `Geist Variable` with native system sans & CJK fallbacks
  - Code & technical tokens: `JetBrains Mono`

## 6. Misuse — Please Avoid

- Do not retype the wordmark in raw unkerned Montserrat or substitute another font.
- Do not stretch, skew, rotate, or alter the 45° diagonal streaming channel angle.
- Do not change the spacing or relative scale between the Meridian Vault symbol and the wordmark.
- Do not add drop shadows, glows, bevels, strokes, or gradients to the flat vector masters.
- Do not recolor the mark outside the approved Spruce Teal and monochrome palette.
