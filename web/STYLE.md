# Web style guide

This guide is for people changing the web app. The app holds personal things that follow you from device to device:
chats, mail, calendar, contacts, files, photos and the browser. People use it many times a day, mostly on a phone. It
should feel like a calm tool that's on your side, not an app that wants attention.

The look is the **Etesian design language**: the Nokia N9's style (light type, lit squircle icons, dark bars over light
pages) brought to the web. It comes from the `@etesian-design/*` packages: tokens, the Quasar theme, Vue components and the
desktop shell. Change those in the etesian-design repository, never by copying their CSS here.

Where things live in `web/src/`:

| file | what |
|---|---|
| `brand.ts` | the product's name and logo |
| `nav.ts` | the sections, their icons and colours |
| `css/tokens.css` | the app's own tokens (`--ph-*`), pointing at the Etesian ones |
| `css/app.css` | the app's global rules |
| `desktop/` | the desktop view |
| `theme.ts` | light and dark mode |
| `toast.ts` | short messages after an action |

If this guide and the code disagree, fix one of them in the same change.

## Principles

1. **Calm.** One accent colour, plain surfaces, nothing decorative without meaning. No looping animation, no sounds, no
   counters for their own sake. Say a status once, in words.
2. **Content first.** The person's messages and pages are the interface. Bars, borders and shadows stay quiet.
3. **Phone first.** Design for 390 px wide, then widen. Nothing depends on hover.
4. **Big targets.** Every control is at least 44 × 44 px (`--ph-tap`), with 8 px between neighbours.
5. **Contrast to WCAG 2.2 AA at least:** 4.5:1 for text, 3:1 for control outlines, meaningful icons and focus rings.
   Never use colour alone: a status has an icon and a word.
6. **Keyboard and screen readers work everywhere.** A sensible tab order, a visible focus ring, landmarks, real buttons
   and links, a label on every control, `role="alert"` for errors and `role="status"` for progress.
7. **Respect reduced motion.** Motion only explains a change. Under `prefers-reduced-motion` it stops.
8. **Plain words** (see [Writing](#writing)).
9. **Private by default.** No content of a person's data in a page title or notification without their say-so. Device
   keys never go in `localStorage`.

## Brand

The product's name and logo live **only** in `src/brand.ts`: `name`, `short`, `tagline`, the icon colours and `logoPath`.
The build and the app read them from there. Never write the product name anywhere else: use `brand.name` in code and
"the app" in prose. To rename or re-logo, edit that file and rebuild.

## Tokens

Components use tokens, never raw values. All tokens are CSS custom properties in `src/css/tokens.css`, set for both colour
modes. Quasar's own variables (`--q-primary` and so on) map onto them.

### Colour

One accent (`--ph-accent`, the N9 link blue), the Etesian greys for surfaces and text, and four status colours
(`--ph-positive`, `--ph-warning`, `--ph-negative`). Each section also has its own colour in `nav.ts`, used only on its
squircle tile, never for text.

- Dark mode isn't an inversion: surfaces get lighter as they rise, and hairlines replace shadows.
- Don't add colours. A new meaning gets an icon and a word in an existing colour.
- Text over an image always sits on a surface.
- Use only token pairs that already meet the contrast rules. For a new pair, work out its ratio first.

### Type

The font is **Nokia Pure Text** if the person has it installed (it is never shipped), otherwise **Fira Sans**, served by
the app. Nothing is loaded from a font service.

| token | size | use |
|---|---|---|
| `--ph-text-caption` | 12 px | labels in the bottom bar, times |
| `--ph-text-small` | 14 px | second lines in lists, hints |
| `--ph-text-body` | 16 px | all reading and typing (phones zoom into smaller fields) |
| `--ph-text-title-s` | 19 px | card headings (`h3`) |
| `--ph-text-title` | 24 px | section headings (`h2`) |
| `--ph-text-headline` | 32 px | the page heading (`h1`, one per page) |

Text and headings use the **light** weight (300), as on the N9. Use regular (400) for small headings, menus and buttons,
and bold (700) only for emphasis. Use sentence case everywhere. Sizes are in `rem` and pages must still work at 200 % zoom.

### Space, shape and motion

- **Space:** a 4 px grid, `--ph-s1` (4) to `--ph-s12` (48). Related things 8 px apart, groups 16 px, sections 24 px.
- **Shapes:** squircles, not circles or rounded squares, for every thumb-sized thing: section tiles, avatars, icon buttons.
- **Depth:** cards are flat, a surface and a hairline. Only things that float above the page cast a shadow: menus,
  dialogs, windows.
- **Motion:** `--ph-dur-1` for press and hover, `--ph-dur-2` for panels, `--ph-dur-3` for page changes. Only a progress
  spinner loops, and it has text for screen readers.

## Layout

Two layouts, both from `@etesian-design/shell`:

- **Classic:** one section at a time. A bar with the apps button, the section's tile and title, its actions and the
  connection status. Below 600 px the actions move to a bottom bar.
- **Desktop** (1024 px and up): sections open as windows, with a menu bar, a dock and widgets, as if the server were a
  computer you sit at.

Sections are defined once in `src/nav.ts`. Each page has exactly one `h1`. Page actions belong in the page, not in a
global bar.

## Components

Use the Etesian Vue components (`@etesian-design/vue`) and Quasar's, themed by Etesian, before building your own.

- **Buttons.** At most one filled (primary) button per view. Labels are verbs: "Save", "Connect", "Sign out". Destructive
  actions are never primary and are confirmed once, in words that say what happens. Icon-only buttons have an
  `aria-label`.
- **Dialogs** are for decisions that block the person. The title says what's happening, then the message, then the
  actions: the safe one ("Cancel") left of the main one. Focus moves in and comes back after. Never use a dialog to say
  something worked.
- **Lists.** Rows at least 44 px high: a main line (what it is), one muted line (when, where, status), at most one action
  at the end. The selected row has the soft accent fill and `aria-current`.
- **Forms.** Labels above the field, never placeholder-only. Hints and errors below; an error says what to do. One
  column. Set `autocomplete` and `inputmode`.
- **Empty, loading and error states:** an icon, a heading, one sentence, at most one action. Empty says what will be
  here. Loading says what's loading and keeps old content visible. Error says what happened and offers a retry.
- **Toasts** (`toast(message, { undo, onExpire })`) only confirm something the person just did ("Saved"), and offer
  **Undo** when possible. Errors are never toasts; they're banners in the page.
- **Status:** an icon, a word and a colour, never colour alone.

## Icons

**Material Symbols, outlined** (Apache-2.0), through Quasar's icon names starting with `sym_o_`. Sizes: 20 px beside
text, 24 px in bars and buttons, 48 px in empty states. An icon has a text label or an `aria-label`; decorative icons are
`aria-hidden`.

To add an icon, just use its `sym_o_` name. The Docker build runs `tools/subset-icons.py`, which keeps only the icons the
app uses.

## Dark mode

The app follows the system by default. Settings → Appearance offers **Match system**, **Light** and **Dark**, saved on
the device. Light is Etesian's **hybrid** mode, the N9 look: light pages under dark bars. `theme.ts` sets `data-hd-mode`
on `<html>`. Images and web pages are never recoloured.

## Writing

- **Plain words, short sentences.** "Connect this browser", not "Authenticate device". Say "device", "code", "sign out";
  avoid "token", "session", "endpoint".
- **Sentence case** everywhere. No full stop on a button or label.
- **Buttons say what will happen:** "Save", "Continue anyway", "Back to the browser".
- **Errors say what happened, then what to do.** Never blame the person, and never show raw error text on its own:
  "That code didn't work. It may have been used already or expired. Ask your server for a new one."
- **Be clear about privacy and what can't be undone:** "Signing out removes this device. It will need a new code to
  connect again."
- **No exclamation marks, emoji, "Oops" or marketing talk.**
- Dates and numbers in the person's locale. Use relative times ("3 min ago") only where they stay up to date.

## Before you send a change

1. Tab through the page: the order matches what you see, every control shows the focus ring.
2. Every control has a name.
3. Check light and dark, at 390 px and 1280 px, and at 200 % zoom: no sideways scrolling, no cut-off text.
4. Targets are at least 44 × 44 px.
5. Nothing moves with reduced motion turned on.
6. Errors and progress are announced to screen readers.
7. Run `npm run check` in `web/`. It type-checks the app and fails if a compiled copy is out of date.

## Code

- **TypeScript, strict.** `npm run build` refuses to build with a type error.
- The protocol's messages are typed in `src/proto.ts`, which follows `internal/proto/proto.go`. Change both together.
- Two files are also served as plain JavaScript: the Android stream (`src/android/stream.ts`, served as
  `cmd/pheandroid/stream.js`) and the service worker (`src/sw.ts`, served as `public/sw.js`). After changing either, run
  `npm run emit`.
- **Add a section:** a line in `src/nav.ts`, a route in `src/router.ts`, a page in `src/pages/`.
- **Change a colour:** change the token in `src/css/tokens.css` in both modes, and check its contrast.
- **Update the Etesian packages:** bump all `@etesian-design/*` packages together.
