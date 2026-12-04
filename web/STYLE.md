# Web style guide

This guide applies to all changes to the web app. The app gives access to personal data across devices: chats, mail,
calendar, contacts, files, photos and Browser. It is used many times a day, mostly on phones, and must be calm and
unobtrusive.

The app uses the **Etesian design language**, which adapts the Nokia N9 style (light type, lit squircle icons, dark bars
over light pages) to the web. It is provided by the `@etesian-design/*` packages: tokens, the Quasar theme, Vue components
and the desktop shell. Make changes to these in the etesian-design repository; never copy their CSS into this repository.

| File in `web/src/` | Contents |
|---|---|
| `brand.ts` | Product name and logo. |
| `nav.ts` | Sections, with their icons and colours. |
| `css/tokens.css` | App tokens (`--ph-*`), mapped to the Etesian tokens. |
| `css/app.css` | Global rules. |
| `desktop/` | Desktop layout. |
| `theme.ts` | Light and dark mode. |
| `toast.ts` | Confirmation messages after an action. |

If this guide and the code disagree, correct one of them in the same change.

## Principles

1. **Calm.** Use one accent colour and plain surfaces, and add decoration only when it carries meaning. Do not use looping
   animation, sounds or counters that serve no purpose. State a status once, in words.
2. **Content first.** The person's messages and pages are the interface. Keep bars, borders and shadows subdued.
3. **Phone first.** Design for a width of 390 px, then for wider screens. No function depends on hover.
4. **Large targets.** Every control is at least 44 × 44 px (`--ph-tap`), with 8 px between adjacent controls.
5. **Contrast.** Meet WCAG 2.2 AA or better: 4.5:1 for text, and 3:1 for control outlines, meaningful icons and focus
   rings. Never use colour alone; a status has an icon and a word.
6. **Keyboard and screen reader access.** Provide a logical tab order, a visible focus ring, landmarks, real buttons and
   links, a label on every control, `role="alert"` for errors and `role="status"` for progress.
7. **Reduced motion.** Use motion only to explain a change, and stop it under `prefers-reduced-motion`.
8. **Plain language.** See [Writing](#writing).
9. **Privacy by default.** Do not show a person's data in a page title or notification without their consent. Never store
   device keys in `localStorage`.

## Brand

The product name and logo are defined only in `src/brand.ts`: `name`, `short`, `tagline`, the icon colours and `logoPath`.
The build and the app read them from this file. Do not write the product name anywhere else; use `brand.name` in code and
"the app" in text. To change the name or logo, edit this file and rebuild.

## Tokens

Components use tokens, never raw values. All tokens are CSS custom properties in `src/css/tokens.css`, defined for both
colour modes. Quasar variables such as `--q-primary` map to them.

### Colour

The palette has one accent (`--ph-accent`, the N9 link blue), the Etesian greys for surfaces and text, and three status
colours (`--ph-positive`, `--ph-warning`, `--ph-negative`). Each section also has a colour in `nav.ts`, used only on its
squircle tile and never for text.

- Dark mode is not an inversion: surfaces become lighter as they rise, and hairlines replace shadows.
- Do not add colours. Express a new meaning with an icon and a word in an existing colour.
- Place text over an image on a surface.
- Use only token pairs that meet the contrast requirements. Calculate the ratio of any new pair before you use it.

### Type

The app uses **Nokia Pure Text** if it is installed on the device, and otherwise **Fira Sans**, which the app serves. Nokia
Pure Text is not distributed with the app. No fonts are loaded from a font service.

| Token | Size | Use |
|---|---|---|
| `--ph-text-caption` | 12 px | Bottom bar labels and times. |
| `--ph-text-small` | 14 px | Secondary lines in lists, and hints. |
| `--ph-text-body` | 16 px | All body text and input fields. Phones zoom into smaller fields. |
| `--ph-text-title-s` | 19 px | Card headings (`h3`). |
| `--ph-text-title` | 24 px | Section headings (`h2`). |
| `--ph-text-headline` | 32 px | Page heading (`h1`, one per page). |

Text and headings use the light weight (300), as on the N9. Use regular (400) for small headings, menus and buttons, and
bold (700) only for emphasis. Use sentence case throughout. Sizes are in `rem`, and pages must remain usable at 200 % zoom.

### Space, shape and motion

| Property | Rule |
|---|---|
| Space | A 4 px grid, from `--ph-s1` (4 px) to `--ph-s12` (48 px). Related items are 8 px apart, groups 16 px, and sections 24 px. |
| Shape | Squircles, not circles or rounded squares, for all thumb-sized elements: section tiles, avatars and icon buttons. |
| Depth | Cards are flat: a surface and a hairline. Only elements that float above the page cast a shadow: menus, dialogs and windows. |
| Motion | `--ph-dur-1` for press and hover, `--ph-dur-2` for panels, `--ph-dur-3` for page changes. Only progress spinners loop, and they have text for screen readers. |

## Layout

`@etesian-design/shell` provides two layouts:

| Layout | Description |
|---|---|
| Classic | Shows one section at a time, under a bar with the apps button, the section's tile and title, its actions and the connection status. Below 600 px, the actions move to a bottom bar. |
| Desktop | From 1024 px. Sections open as windows, with a menu bar, a dock and widgets, so the server works like a desktop computer. |

Sections are defined once in `src/nav.ts`. Each page has exactly one `h1`. Page actions belong in the page, not in a
global bar.

## Components

Use the Etesian Vue components (`@etesian-design/vue`) and the Etesian-themed Quasar components before you build new ones.

| Component | Rules |
|---|---|
| Buttons | A view has at most one filled (primary) button. Labels are verbs: "Save", "Connect", "Sign out". Destructive actions are never primary and require one confirmation that states the result. Icon-only buttons have an `aria-label`. |
| Dialogs | Use dialogs only for decisions that block the person. The title states the situation, followed by the message and the actions, with the safe action ("Cancel") to the left of the main one. Focus moves into the dialog and returns afterwards. Never use a dialog to confirm success. |
| Lists | Rows are at least 44 px high, with a main line (the item), one muted line (time, place or status) and at most one action at the end. The selected row has the soft accent fill and `aria-current`. |
| Forms | Place labels above fields; never rely on placeholders alone. Place hints and errors below the field; an error states what to do. Use one column, and set `autocomplete` and `inputmode`. |
| Empty, loading and error states | Show an icon, a heading, one sentence and at most one action. An empty state describes what will appear. A loading state names what is loading and keeps existing content visible. An error state describes the problem and offers a retry. |
| Toasts | `toast(message, { undo, onExpire })` only confirms an action the person just took ("Saved"), and offers **Undo** when possible. Show errors as banners in the page, never as toasts. |
| Status | Show an icon, a word and a colour; never colour alone. |

## Icons

The app uses **Material Symbols Outlined** (Apache-2.0), through Quasar icon names that start with `sym_o_`. Icons are
20 px beside text, 24 px in bars and buttons, and 48 px in empty states. Every icon has a text label or an `aria-label`;
decorative icons are `aria-hidden`.

To add an icon, use its `sym_o_` name. The Docker build runs `tools/subset-icons.py`, which keeps only the icons the app
uses.

## Dark mode

The app follows the system setting by default. **Settings → Appearance** offers **Match system**, **Light** and **Dark**,
and stores the choice on the device. **Light** uses the Etesian hybrid mode, which matches the N9: light pages under dark
bars. `theme.ts` sets `data-hd-mode` on `<html>`. Images and web pages are never recoloured.

## Writing

- **Use plain words and short sentences.** Write "Connect this browser", not "Authenticate device". Use "device", "code"
  and "sign out"; avoid "token", "session" and "endpoint".
- **Use sentence case** throughout. Do not end a button or label with a full stop.
- **Name the result on buttons:** "Save", "Continue anyway", "Back to the browser".
- **State what happened, then what to do.** Never blame the person, and never show raw error text by itself: "That code
  didn't work. It may have been used already or expired. Ask your server for a new one."
- **State privacy effects and irreversible actions clearly:** "Signing out removes this device. It will need a new code to
  connect again."
- **Do not use exclamation marks, emoji, "Oops" or marketing language.**
- **Format dates and numbers** in the person's locale. Use relative times ("3 min ago") only where they update.

## Checklist

Before you submit a change, confirm the following:

1. The tab order matches the visual order, and every control shows the focus ring.
2. Every control has an accessible name.
3. In light and dark mode, at 390 px and 1280 px, and at 200 % zoom, the page has no horizontal scrolling and no clipped
   text.
4. Targets are at least 44 × 44 px.
5. Nothing moves when reduced motion is on.
6. Screen readers announce errors and progress.
7. `npm run check` in `web/` passes. It type-checks the app and fails if a compiled copy is out of date.

## Code

- The app uses strict TypeScript. `npm run build` fails on any type error.
- Protocol messages are typed in `src/proto.ts`, which mirrors `internal/proto/proto.go`. Change both files together.
- Two files are also served as plain JavaScript: the Android stream (`src/android/stream.ts`, served as
  `cmd/pheandroid/stream.js`) and the service worker (`src/sw.ts`, served as `public/sw.js`). After you change either
  file, run `npm run emit`.

| Task | Steps |
|---|---|
| Add a section | Add an entry to `src/nav.ts`, a route to `src/router.ts` and a page to `src/pages/`. |
| Change a colour | Change the token in `src/css/tokens.css` for both modes, and check its contrast. |
| Update the Etesian packages | Update all `@etesian-design/*` packages together. |
