# Design: Nota rangkap tiga

The interface of Temu.in from the branch `redesign/front-end` on. What it replaces, and why, is in [UI_AUDIT.md](UI_AUDIT.md).

## Assumptions

The brief was blank, so these come from the repository.

| Question | Assumption |
|---|---|
| Product and audience | Booking a time at a salon, clinic, studio or workshop in Indonesia. Customers on a phone; owners who until now kept a book on the counter; a small team that keeps order |
| The one action | A customer picks a free time and books it |
| Feel, in three words | Exact, familiar, brisk |
| Brand assets that stay | The name "Temu.in". The commit the work started from had no logo; the calendar icon and the teal were made later and are not treated as fixed |
| References | None given. The reference is the object itself: a *nota rangkap tiga* from any stationery shop in Indonesia |
| Out of scope | API, routes, business rules. E-mails, which the API renders: they keep their old teal header (see "Not done") |
| `frontend-design` skill | Not available in this environment |
| Styling | Tailwind 4 with CSS variables stays. No reason to leave it |

## Three directions

**1. Kalender toko.** The calendar every shop gives away: art paper, spot red and blue, huge condensed numerals, the *pasaran* day under each date and the shop's name printed at the foot. Lovely, and close to what exists. Rejected: it is about dates, and people buy an hour. It also has nothing to say on a payment, a refund or an audit log, which is most of this product.

**2. Buku janji.** The appointment book on the counter: hours down the margin, names in pencil, a ruler line through what is over. Strong for owners. Rejected as the whole: a customer never sees that book, and "paper with lines and handwriting" fits any notes app. Its best idea, today read down the page with a line where the clock stands, moves into the chosen direction.

**3. Nota rangkap tiga.** Chosen. The carbonless receipt pad: one form, written once, that comes out three times. White for the customer, pink for the shop, yellow for the archive.

## Concept

A booking is one form with three copies: the customer holds the white one, the business the pink one, and Temu.in keeps the yellow one to settle money when something goes wrong. The colour of the page says whose copy you are looking at, printed green is what the form says, and blue pen is what somebody filled in.

It fits because everybody in this audience has held one. It has a place for exactly what this product has to state (who, what, when, how much, paid or not), it makes lists and tables the native form instead of cards, and the three colours are the three roles that already exist in the code: customer, provider, administrator. Swap the logo for that of a competitor without shops, or outside Indonesia, and it stops making sense.

## Colour

Colours have jobs. Nothing is coloured for decoration.

| Role | Name | Means |
|---|---|---|
| `ground` | the paper | Whose copy: white, pink or yellow |
| `print` | form green | What is printed: headings, labels, strong lines |
| `pen` | ballpoint blue | What a person fills in or can do: values, links in use, the primary button, the stamp |
| `num` | numbering red | The number of a booking, Sundays and closed days, and what destroys or failed |
| `ink`, `soft` | body text | Sentences |
| `mark` | highlighter | The one thing that waits for you |
| `rule`, `rule-strong` | lines | Structure; `rule-strong` is the edge of every control |

Contrast on the paper of each copy. Every other pair in use was computed as well; none is below 4.5 for text or 3 for the edge of a control.

| Light | value | white `#fbfdfc` | pink `#fbe3e8` | yellow `#fbf0bd` |
|---|---|---:|---:|---:|
| `ink` | `#16211d` | 16.2 | 13.6 | 14.4 |
| `soft` | per paper | 7.1 | 6.9 | 7.1 |
| `print` | `#0a5c47` | 7.8 | 6.5 | 6.9 |
| `pen` | `#2338c4` | 8.4 | 7.1 | 7.5 |
| `num` | `#b81529` | 6.5 | 5.4 | 5.8 |
| `rule-strong` | per paper | 3.8 | 4.1 | 4.1 |

The dark theme is the carbon sheet between the copies: blue-black, with a rose or an amber cast for the other two.

| Dark | value | white `#141a2a` | pink `#26161c` | yellow `#211d0e` |
|---|---|---:|---:|---:|
| `ink` | `#eaeff2` | 15.0 | 14.9 | 14.5 |
| `soft` | per paper | 8.5 | 8.8 | 9.2 |
| `print` | `#93d6bd` | 10.4 | 10.4 | 10.1 |
| `pen` | `#aebcff` | 9.4 | 9.4 | 9.2 |
| `num` | `#ff9ca8` | 8.7 | 8.7 | 8.5 |
| `rule-strong` | per paper | 5.2 | 5.4 | 5.7 |

Rules: white text only on `pen` (8.6) and `num` (6.6). Status is never colour alone; it is a ticked, empty or crossed box with a word.

## Type

**Archivo** (Omnibus-Type, SIL Open Font License 1.1, no reserved font name). A grotesque from job printing with a width axis, so one family does what a print shop does with three: wide for headings, narrow for labels and numbers. Cut to Latin, width 75–112 and weight 400–800: 57 kB.

**Besley** semibold (Indestructible Type, SIL OFL 1.1, no reserved font name), digits only: 3 kB. The number of a booking, as the numbering machine stamps it. Used nowhere else.

| Style | Size / line | Width | Weight | Use |
|---|---|---|---|---|
| `display` | clamp(2.25–5.25rem) / 0.98 | 108 | 760 | One per page at most: home, for-business, today's date |
| `title` | clamp(1.75–2.75rem) / 1.05 | 108 | 750 | Page heading |
| `heading` | 1.375rem / 1.2 | 106 | 740 | Section |
| `name` | 1.1875rem / 1.3 | 100 | 660 | The subject of a row |
| `body` | 1rem / 1.5 | 100 | 400 | At most 64 characters a line |
| `label` | 0.875rem / 1.3 | 88 | 560 | Labels of the form, table heads, in `print`. Sentence case |
| `figure` | inherits | 80 | 680 | Times, prices, counts. Tabular |

## Space, lines, corners, height

- **The page is the sheet.** Content lies on the paper itself. No cards on a grey desk.
- **Lines carry the structure.** 1 px `rule` between rows, 2 px `print` above a list or a total, a double 3 px `print` under a letterhead. A section is a heading and a line.
- **Boxes only for things you could pick up:** a docket, a dialog, a menu.
- Grid: 12 columns, 72 rem at most, 1 rem gutter on phones, 2 rem from 768 px. Working areas are 80 rem.
- Spacing: 4 px steps. Rows 12–16 px, between sections 56 px on a phone and 88 px on a desk.
- Corners: 0 for paper, 3 px for buttons and fields. Nothing else.
- Height: a sheet on top shows the edges of the copies under it (8 px offset, 1.5 px line). There are no blurred shadows.
- Touch targets are 44 px. Dense tables are for screens from 768 px; on a phone a row becomes two lines.

## Templates

```
HOME  /                                     SEARCH  /search
┌──────────────────────────────────────┐    ┌──────────────────────────────────────┐
│ Temu.in  Cari  Booking saya    Masuk │    │ 3 usaha                              │
╞══════════════════════════════════════╡    │ ┌─[layanan]────────┬[kota]───┬ Cari ┐│
│ Bikin janji temu tanpa               │    │ └──────────────────┴─────────┴──────┘│
│ tanya jadwal kosong.                 │    │ Kategori▾ Harga Penilaian▾  Urutkan▾ │
│ ┌ Layanan ───────┬ Kota ─────┬──────┐│    │ ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━ │
│ │ potong rambut  │ Semua kota│ Cari ││    │ Klinik Gigi Pratama   4,5  Gratis    │
│ └────────────────┴───────────┴──────┘│    │ Kesehatan, Makassar   (2)            │
│ Atau pilih: Kecantikan, Kesehatan, … │    │ ──────────────────────────────────── │
│                                      │    │ Salon Melati          4,5  Rp120.000 │
│ Penilaian tertinggi   ┌ Jam kosong ─┐│    │ Kecantikan, Jakarta   (2)            │
│ ━━━━━━━━━━━━━━━━━━━   │ Usaha       │├┐   └──────────────────────────────────────┘
│ Klinik Gigi  4,5  …   │ Layanan     │││
│ ───────────────────   │ Hari, jam   │││   BUSINESS  /p/:slug
│ Salon Melati 4,5  …   │ Jumlah      │││   ┌───────────────────────┬──────────────┐
│                       └─[Booking]───┘││   │ Salon Melati          │ ┌ Nota ─────┐│
│ Satu janji, tiga rangkap └────────────┘│   │ Kecantikan, Jakarta   │ │ Layanan ▾ ││
│ [ putih ][ merah muda ][ kuning ]    │    │ (photos, if any)      │ │ Hari  jam ││
└──────────────────────────────────────┘    │ Daftar harga ━━━━━━━━ │ │ Jumlah    ││
                                            │ Potong rambut 45' 120 │ │ [Booking] ││
BOOK  /p/:slug/book                         │ ───────────────────── │ └───────────┘│
┌──────────────┬───────────────────────┐    │ Ulasan ━━━━━━━━━━━━━━ │ Jam buka     │
│┌ Salon Melati┐ Waktu ━━━━━━━━━ 2 / 4 │    │                       │ Lokasi       │
││ Layanan Ubah││ Dengan siapa?        │    └───────────────────────┴──────────────┘
││ Waktu       ││ ┌ Desember ┐ Pagi    │
││ Atas nama   ││ │ 25 26 28 │ 09.45   │    BOOKING  /bookings/:id
││ Harga       ││ └──────────┘ 10.30   │    ┌───────────────────────┬──────────────┐
│└─────────────┘│ Daftar tunggu        │    │ ┌ Salon Melati  No 015┐│ Lokasi       │
└──────────────┴───────────────────────┘    │ │ Rabu 6 │ 10.00–10.45 ││              │
 finished steps are lines on the nota; on   │ │ Layanan  Potong…    ││ Pindah, batal│
 a phone it stands above the open step      │ │ Jumlah   Rp96.000   ││              │
                                            │ └────────────── LUNAS ┘│              │
TODAY  /dashboard  (pink)                   └───────────────────────┴──────────────┘
┌─────────┬────────────────────────────┐
│ Hari ini│ Jumat, 25 Desember  [Catat]│    MY BOOKINGS  /bookings
│ Kalender│ ━━━━━━━━━━━━━━━━━━━━━━━━━━ │    ┌──────────────────────────────────────┐
│ Booking │ 09.00  Tante Lina   ☑      │    │ Akan datang  Riwayat  Daftar tunggu  │
│         │ ── Sekarang 14.20 ──────── │    │ ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━ │
│ Usaha   │ 15.45  Ibu Ratna    ☐      │    │ Sen 28 Des │ Konsultasi gigi         │
│ Layanan │                            │    │ 10.00      │ Klinik Gigi Pratama  ☐  │
│ …       │ Besok ━━━━━━━━━━━━━━━━━━━━ │    │ ───────────┼──────────────────────── │
└─────────┴────────────────────────────┘    └──────────────────────────────────────┘

TABLE (pink and yellow)                     FORM (all)
┌─────────┬────────────────────────────┐    ┌──────────────────────────────────────┐
│ groups  │ Pembayaran                 │    │ Masuk                                │
│         │ Cari [____]  Status [__▾]  │    │ Email                                │
│         │ ━━━━━━━━━━━━━━━━━━━━━━━━━━ │    │ budi@…______________________________ │
│         │ label  label  label  label │    │ Kata sandi                           │
│         │ ────────────────────────── │    │ ••••••••____________________________ │
│         │ value  value  value  value │    │ [Masuk]                              │
└─────────┴────────────────────────────┘    └──────────────────────────────────────┘
```

## Signature element

**The nota.** One component, the only boxed object on a page: letterhead with a double line, the red number, lines with a printed label and a value in blue pen, a total under a heavy line, the other two copies showing at its edge. It is the summary while booking, the example on the front page, the business's quick booking, the booking itself, the receipt, and the widget. Everything around it is type and lines.

## Voice

Plain Indonesian as people say it at the counter, and plain English. The existing copy already does this and mostly stays.

- Say the fact and its condition: "Kembali 100% sampai Selasa, 5 Januari pukul 10.00 WIB".
- A button says what happens: "Booking dan bayar Rp96.000", "Batalkan booking", not "Lanjutkan" or "OK".
- An empty list says what will stand there and offers one step.
- An error says what to do now.
- No exclamation marks, no "mudah", "terbaik" or "solusi".

## Motion

Every movement has one of these jobs: feedback, show what changed, keep the place, point once, or the signature.

| Token | Value | For |
|---|---|---|
| `--t-tap` | 100 ms | A button gives way, a box is ticked |
| `--t-state` | 180 ms | A value is written, a menu, a row changes |
| `--t-layout` | 300 ms | A dialog, a page turns, the calendar moves a month |
| `--t-leave` | 120 ms | Everything that goes away |
| `--t-sign` | 900 ms | The signature, all parts together |
| `--ease-arrive` | `cubic-bezier(.22,.8,.3,1)` | Things that arrive |
| `--ease-leave` | `cubic-bezier(.5,0,.9,.4)` | Things that leave |
| `--ease-travel` | `cubic-bezier(.5,0,.15,1)` | Things that move from here to there |
| `--ease-press` | `linear(…)`, a spring that overshoots once by 4 % | The stamp |

| Where | What moves | Job | How |
|---|---|---|---|
| Buttons | 1 px down while pressed | feedback | `transform` |
| Tick boxes, switch | The tick is drawn | feedback | `stroke-dashoffset` |
| Nota while booking | The new value is written from left to right; the old one is gone first | what changed | `clip-path`, on one line |
| Steps of a booking | The choice is written on the nota, then the next question appears in the same place. The nota and the heading stay | what changed | `written` and `opacity` |
| Free times | A time somebody else just took is struck through, then leaves | what changed | `opacity`, a line with `scaleX` |
| List to page | The name of the business, or the booking, moves to its place on the next page | keep the place | View Transitions, two shared names |
| Page to page | The old page is gone in 120 ms, the new one is there; no slide | keep the place | View Transitions on the root |
| Calendars | The next week or month comes from the side it lies on. The old one is gone at once, so turning quickly never waits | keep the place | `translate`, `opacity` with `@starting-style`, per sheet |
| Questions about costs | The answer unfolds | keep the place | `block-size` of `::details-content`. This is layout, on purpose: what is below has to move, and it is a few lines of text. Behind `@supports` |
| Dialog, phone sheet, menu | Comes from where it was opened | keep the place | `transform`, `opacity` with `@starting-style` |
| Loading | Empty lines of the form in the size of what comes; the text appears in them without a shift | what changed | `opacity` |
| Now line | Moves with the clock, without animation | – | – |

**Signature: the copies part.** When a booking becomes certain (paid, or a free one confirmed), once, on the booking itself:

| ms | |
|---|---|
| 0–180 | The stamp comes down on the white sheet: LUNAS or TERCATAT. The sheet gives by 2 px |
| 210–470 | The white sheet comes loose from the pad: it drops 10 px and turns by less than a degree |
| 340–900 | The pink copy under it slides out to the right and back, until only its edge shows. The sentence "Rangkap merah muda sudah ada di Salon Melati" stands above it from the start |

What stays still: everything else. What it says: the business has it too. It never blocks: all buttons work from the first frame, leaving the page ends it, and it does not play again on reload.

Rules:

- Only `transform`, `opacity` and `clip-path` move, except the unfolding answer.
- Everything is native: CSS transitions, `@starting-style`, View Transitions through React Router. No motion library; the one that supplied the old defaults (`tw-animate-css`) is removed.
- Without support for View Transitions or `@starting-style` the change is instant and complete.
- `prefers-reduced-motion`: no movement, no drawing; the stamp and the copies are simply there, and a taken time is struck through without fading.
- Nothing starts hidden waiting for JavaScript or for scrolling. The largest text of a page is visible from the first paint.

## Not done

Filled in at the end of the work.
