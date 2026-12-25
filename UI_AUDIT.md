# UI audit

State of the front end at commit `b292116`, before the rebuild on `redesign/front-end`. The new direction is in [DESIGN.md](DESIGN.md).

## Baseline

| Check | Result |
|---|---|
| `npm run build` | passes, 1 warning (main chunk over 500 kB) |
| `npm run lint` (ESLint and translations) | passes, 1,122 texts in both languages |
| `tsc -b` | passes |
| `npm test` | 61 of 61 pass |
| Playwright | 91 pass, 1 skipped (keyboard test on phones) |
| Console errors, sideways scrolling | none on 61 screens at 390, 768 and 1440 px |

Existing failures: none. Existing weakness: layout shift above 0.1 on 10 screens, because skeletons do not have the size of what replaces them.

| Route | LCP 390 / 768 / 1440 (ms) | CLS 390 / 768 / 1440 |
|---|---:|---:|
| `/` | 144 / 84 / 92 | 0.021 / 0.022 / 0.011 |
| `/search` | 104 / 88 / 88 | **0.101** / **0.240** / 0.032 |
| `/search?category=` | 112 / 92 / 148 | **0.241** / 0.022 / 0.032 |
| `/p/:slug` | 152 / 108 / 100 | 0.000 / 0.000 / 0.000 |
| `/p/:slug/book` | 100 / 84 / 88 | 0.000 / 0.020 / 0.000 |
| `/bookings` | 464 / 244 / 208 | **0.121** / 0.089 / 0.059 |
| `/bookings/:id` | 100 / 136 / 108 | 0.000 / 0.000 / 0.000 |
| `/notifications` | 104 / 108 / 92 | **0.335** / **0.102** / 0.066 |
| `/dashboard` | 600 / 276 / 196 | **0.346** / **0.234** / **0.136** |
| `/dashboard/calendar` | 168 / 120 / 208 | 0.060 / **0.200** / 0.001 |
| `/dashboard/hours` | 144 / 152 / 160 | 0.053 / **0.172** / 0.084 |
| `/admin` | 476 / 260 / 168 | 0.000 / 0.000 / 0.000 |

Measured in Chromium against the production image on this machine, without throttling. The comparison on a slow line is at the end of this file.

## What works and stays

- The copy is plain and specific in both languages. No "unlock", "seamless" or "solusi terbaik"; no invented numbers, testimonials or logos.
- No gradients, glow, glass, all-caps eyebrows, italics in headlines, hover lifts or scroll reveals.
- Red already has one meaning in dates: Sundays and closed days, as on every Indonesian calendar.
- Semantics, focus order, labels, skip link, 44 px targets, phone-first layouts and the two themes.
- Behaviour: drafts survive signing in, live free times, state always from the server.

## What is generic

"Count" is the number of uses in `frontend/src`.

| # | Pattern | Where | Why it fails this product | Verdict |
|---|---|---|---|---|
| 1 | One white rounded box for everything: `rounded-2xl border bg-surface p-4 sm:p-6` | `Card` in `components/ui/layout.tsx` (44 uses in 18 files), 21 × `rounded-2xl`, 18 × `rounded-xl` | A price, an address, a review and a warning all look the same, so nothing leads. The product is about lines in a schedule and on a receipt, and has no lines | Replace with ruled sections. Boxes only for things that are objects: a docket or a dialog |
| 2 | Boxes inside boxes | `book-page.tsx` (choices inside a step card), `provider-page.tsx`, `pages.tsx` of provider and admin | Borders compete with the content on a 390 px screen and cost 64 px of width | Delete the outer one |
| 3 | Initials in a tinted rectangle where a photo is missing | `provider-card.tsx`, `provider-page.tsx` | The largest thing in search and on a business page says "SM". It hides that there is no photo and pushes the price list below the fold | Delete. No photo means no picture area |
| 4 | Three-column card grid of businesses | `ProviderGrid`, home, search, favourites | People compare price, city and rating. A grid makes them jump; a list lets them run down a column | Replace with a ruled list |
| 5 | "How it works" as three equal cards with big 1, 2, 3 | `home-page.tsx` | The template of every booking site. The facts in it (held for 30 minutes, reminder the day before) are good but have no link to what they are about | Replace: explain them on a real docket, next to the line they concern |
| 6 | Hero in two columns with a decorative picture | `home-page.tsx`, `WallCalendar` | The tilted calendar cannot be used and shows no free time. The one thing the product sells is missing from its own front page | Replace: the hero is the form itself, with real free times |
| 7 | Tinted hero band above a grid of claims | `for-business-page.tsx` | Four headings under four coloured lines would suit any scheduling product | Replace: show the owner's copy of a booking |
| 8 | Teal as the only idea of the brand; mint tints (21 × `bg-brand-soft`) | `styles/index.css` | A health-app default. The same mint marks a selection, an info box, a hero and an empty photo | Replace with colours that have jobs |
| 9 | Plus Jakarta Sans, extra bold and tight, on every heading (17 ×), with Anton for numbers | `styles/index.css` | The most common pairing of the moment. Anton at 24 px in a list is a poster in a sentence | Replace |
| 10 | Icon plus label everywhere: 24 navigation icons, icons on most buttons, a pin before every city, a clock before every duration | `layouts.tsx`, most pages, 22 files import Lucide | Twelve abstract icons in a column do not help anybody find "Saldo". The words do | Delete where a word already says it. Keep on the phone's bottom bar, close, back, reveal password |
| 11 | Tinted pill for every status (27 × `Badge`) | all lists | Twenty green "Terkonfirmasi" pills in a column shout about the normal case and hide the one that waits for money | Replace with a mark and a word; only exceptions get weight |
| 12 | Row of stat cards | `stat.tsx`, `/dashboard`, `/dashboard/reports`, `/admin` | On "Hari ini" the monthly totals stand above today's first customer | Move below the day; print as a line of totals, not cards |
| 13 | Component-library defaults: `zoom-in-95`, `fade-in`, `shadow-xl`, sliding tab pill, `accent-color` checkboxes, pulsing grey skeletons, spinner in the middle of the page | `menu.tsx`, `dialog.tsx`, `layout.tsx` (Tabs), `form.tsx`, `feedback.tsx` | They belong to the library, not to this product, and the skeletons cause the layout shift above | Replace |
| 14 | Dashed box around "nothing here" | `EmptyState` (37 mentions) | The same box for "no reviews yet" and "nothing found", without what to do next in several places | Replace with an empty line and one action |
| 15 | Translucent blurred header | `layouts.tsx` | Decoration; content shows through behind text | Delete |
| 16 | Sidebar of twelve equal entries | `ConsoleLayout` | Today, calendar and bookings are opened all day, categories once a year. Same weight for all | Replace with grouped entries |
| 17 | The calendar leaf repeated on every row | `CalendarLeaf` in bookings and dashboard | Six small calendars under each other are six pictures; the reader wants to compare dates | Replace with a date column. One large date only on the booking itself |
| 18 | Nothing moves with meaning: pages are swapped, steps jump open, a taken time disappears without a word, payment ends in a green box | all | The important changes (your time is held, the time was just taken, you have paid) look like any other render | Replace with the motion system |

## Also to fix on the way

- Layout shift (table above).
- `/embed`, `/offline.html`, the app icons, the manifest colour and `og.png` use the old colours and have to change with the rest.
- E-mails are rendered by the API and keep the old teal header. Outside this rebuild; noted in DESIGN.md.

## What became of it

| # | Now |
|---|---|
| 1, 2 | `Card` is gone. `Section` is a heading and a 2 px line on the page itself. Boxes are left for the nota, dialogs, menus, the form on the front page, the blocks in the calendar, and the note that asks to verify an e-mail address. A message is a tinted strip |
| 3 | No picture area without a photo |
| 4 | `ProviderList`: one line per business, with rating and price in columns |
| 5 | A plain list, "Setelah Anda booking": pay, reminder, change, and what happens when the business cancels. A first version with three coloured panels was the same card grid again and was removed after the critique |
| 6 | The hero is the search form. Next to the list stands a nota with the next real free time of a real business, one click from being booked |
| 7 | Each claim stands on the line of the pink nota it is about, because that copy is what the owner gets |
| 8 | Colours have jobs: print, pen, number, marker. `styles/index.css` has nothing else |
| 9 | Archivo in several widths, and Besley's digits for booking numbers only |
| 10 | Icons left: the phone's bottom bar and bell, close, reveal password, previous and next, the heart that shows its state, the arrow of an unfolding answer, and the star of a rating |
| 11 | `Status`. A list shows only the word, grey when all is as usual. One's own bookings and the day of a business leave out "Terkonfirmasi". A box, ticked, empty, crossed or struck out, stands before the word where one thing is described: a nota, a security setting. Only what the reader has to do now is highlighted |
| 12 | Today's appointments come first. The month stands beside or below them; reports have a line of `Totals` |
| 13 | Dialog, menu, tabs, checkbox, radio, switch and toast are drawn for this form. Loading shows empty lines in the size of what comes, and "Memuat…" after a second |
| 14 | Ruled empty lines, one sentence, one action where there is one to take |
| 15 | Opaque, with the double line of the letterhead |
| 16 | Today, calendar and bookings first and without a heading; the rest in groups. On phones the first three at the foot, all others behind "Lainnya" |
| 17 | `DateCell`, a column to compare; one large date on the booking itself. "Hari ini" is read down the page with a line where the clock stands |
| 18 | DESIGN.md, "Motion" |

Also done: the widget, the offline page, icons, manifest and share image. Not done: e-mails, which the API renders.

## Measured again

On the finished branch, with the same tools.

| Check | Before | After |
|---|---|---|
| `npm run build` | passes, 1 warning (main chunk over 500 kB) | passes, the same warning; the chunk is 11 kB smaller compressed |
| `npm run lint` | passes | passes, 1,156 texts in both languages |
| `tsc -b` | passes | passes |
| `npm test` | 61 of 61 | 61 of 61 |
| Playwright, with axe on every page in both themes | 91 pass, 1 skipped | 91 pass, 1 skipped |
| Console errors, sideways scrolling, 61 screens at three widths | none | none |
| Screens with layout shift above 0.1 | 14 of 183 | none; the highest is 0.07 when the typeface arrives 1.5 s late |

Largest paint and layout shift on a phone behind a slow line: 1.6 Mbit/s, 150 ms, processor four times slower, HTTP/2 as in production, empty cache. Median of 3 to 5 runs, old and new in turn on the same machine.

| Route | LCP before | LCP after | CLS before | CLS after |
|---|---:|---:|---:|---:|
| `/` | 2.16 s | 2.02 s | 0.021 | 0.043 |
| `/search` | 2.45 s | 2.10 s | 0.101 | 0.000 |
| `/p/:slug` | 2.20 s | 2.19 s | 0.000 | 0.011 |
| `/p/:slug/book` | 2.64 s | 2.34 s | 0.000 | 0.000 |
| `/login` | 2.39 s | 2.21 s | 0.000 | 0.000 |
| `/bookings` | 2.26 s | 2.18 s | 0.056 | 0.001 |
| `/bookings/:id` | 2.44 s | 2.40 s | 0.000 | 0.061 |
| `/dashboard` | 2.94 s | 2.54 s | 0.150 | 0.000 |
| `/dashboard/calendar` | 2.48 s | 2.42 s | 0.060 | 0.046 |

The shift that is new on `/bookings/:id` is the typeface: it is no longer fetched before the code of the page, so on a slow line the text is there first in Arial and is set again in Archivo.

Pictures: `docs/design/screens/`. Each shows the old screen on the left and the new one on the right, at 390 and 1440 px; `motion-*.webp` show movements at 0, 25, 50, 75 and 100 %.
