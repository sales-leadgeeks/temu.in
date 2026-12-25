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
| `mark` | highlighter | Something the reader has to do now: pay, take an offer, decide. Never what is merely unfinished |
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

The dark theme is the carbon sheet between the copies: blue-black, with a rose or an amber cast for the other two. It is for screens; what is printed is printed on white.

| Dark | value | white `#141a2a` | pink `#26161c` | yellow `#211d0e` |
|---|---|---:|---:|---:|
| `ink` | `#eaeff2` | 15.0 | 14.9 | 14.5 |
| `soft` | per paper | 8.5 | 8.8 | 9.2 |
| `print` | `#93d6bd` | 10.4 | 10.4 | 10.1 |
| `pen` | `#aebcff` | 9.4 | 9.4 | 9.2 |
| `num` | `#ff9ca8` | 8.7 | 8.7 | 8.5 |
| `rule-strong` | per paper | 5.2 | 5.4 | 5.7 |

Rules:

- White text only on `pen` (8.6) and `num` (6.6).
- A state is always a word. Where one thing is described (a nota, a setting) it has a box before it, ticked, empty, crossed or struck out. In a list it is only the word: grey when all is as usual, black when it is not over. In one's own bookings and in the day of a business "terkonfirmasi" is left out altogether.
- What can be chosen is blue: a free day, a service, a time. The square box is for things that are ticked; one of several is a circle.
- Red is for the question "Batalkan booking ini?", not for the word "Hapus" in every row.

## Type

**Archivo** (Omnibus-Type, SIL Open Font License 1.1, no reserved font name). A grotesque from job printing with a width axis, so one family does what a print shop does with three: wide for headings, narrow for labels and numbers. Cut to width 75–112 and weight 400–800, in two files: 41 kB for what Indonesian and English need, and the accented letters, which are loaded only when a text has one.

**Besley** semibold (Indestructible Type, SIL OFL 1.1, no reserved font name), digits only: 3 kB. The number of a booking, as the numbering machine stamps it. Used nowhere else.

| Style | Size / line | Width | Weight | Use |
|---|---|---|---|---|
| `display` | clamp(2.25–5.25rem) / 0.98 | 108 | 760 | Home and for-business only |
| `title` | clamp(1.75–2.75rem) / 1.05 | 108 | 750 | Page heading. On its own page the name of a business goes up to 3.75rem while it is short |
| `heading` | 1.375rem / 1.2 | 106 | 740 | Section |
| `name` | 1.1875rem / 1.3 | 100 | 660 | The subject of a row |
| `body` | 1rem / 1.5 | 100 | 400 | At most 64 characters a line |
| `small` | 0.9375rem | 100 | inherits | Hints and second lines |
| `label` | 0.875rem / 1.3 | 88 | 560 | Labels of the form, table heads, in `print`. Sentence case |
| `figure` | inherits | 80 | 680 | Times, prices, counts. Tabular |

In running text there are three weights: 400, 560 and 670. Times are written with a colon everywhere (10:00), also in Indonesian sentences, so that a deadline and a calendar can be compared.

## Space, lines, corners, height

- **The page is the sheet.** Content lies on the paper itself. No cards on a grey desk.
- **Lines carry the structure.** 1 px `rule` between rows, 2 px `print` above a list or a total, a double 3 px `print` under a letterhead. A section is a heading and a line.
- **Boxes only for things you could pick up:** the nota, the form on the front page, a dialog, a menu, a block in the calendar.
- **Two ranks of section.** What people come for (prices, reviews, appointments) has a heading with a 2 px line; what they look up (address, hours, rules) has a small heading with a thin one.
- Grid: 72 rem at most, 1 rem gutter on phones, 2 rem from 768 px. Working areas are 80 rem. Narrower pages keep the left edge of the others.
- Spacing: 4 px steps. Rows 12–16 px, between sections 56 px, on the front page and for businesses 80 to 96 px.
- Corners: 0 for paper, 3 px for buttons and fields. The front page is the exception, see "The front page".
- Height: a sheet on top shows the edges of the copies under it (8 px offset, 1.5 px line). There are no blurred shadows, except on the front page.
- Buttons, fields and choices are 44 px high or more, small buttons in rows 36 px; a link in a list or a sentence is at least 24 px (WCAG 2.5.8).
- A table stacks its rows when the table itself, not the screen, has too little room for its columns.

## Templates

```
HOME  /                                     SEARCH  /search
┌──────────────────────────────────────┐    ┌──────────────────────────────────────┐
│ Temu.in  Cari  Booking saya    Masuk │    │ Semua penyedia                       │
╞══════════════════════════════════════╡    │ Layanan ________________ [Cari] Kota▾│
│ Bikin janji temu     ╭ Jam kosong  (◷)    │ Kategori▾ Harga Penilaian▾  Urutkan▾ │
│ tanpa tanya          │ Sab 26 Des    │    │ ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━ │
│ jadwal kosong.       │ 09:00 WITA    │    │ Klinik Gigi Pratama   4,5  Gratis    │
│ ╭ Layanan ┬ Kota ┬──╮│╭ Layanan ────╮│    │ Kesehatan, Makassar                  │
│ │ potong… │ Semua│▣ │││ Harga       ││    │ ──────────────────────────────────── │
│ ╰─────────┴──────┴──╯╰┴[Ambil jam]──┴╯    │ Salon Melati          4,5  Rp120.000 │
│ Atau pilih: ▣ ▣ ▣ ▣ ▣ ▣ ▣ ▣ ▣        │    └──────────────────────────────────────┘
│                                      │
│ Penilaian tertinggi   Setelah booking│    BUSINESS  /p/:slug
│ ━━━━━━━━━━━━━━━━━━━   ━━━━━━━━━━━━━━━│    ┌───────────────────────┬──────────────┐
│ Klinik Gigi  4,5  …   Bayar   30 mnt │    │ Salon Melati          │ ┌ Nota ─────┐│
│ ───────────────────   ───────────────│    │ Kecantikan, Jakarta   │ │ Layanan ▾ ││
│ Studio Foto  4,5  …   Tidak jadi 100%│    │ (photos, if any)      │ │ Waktu     ││
│ ───────────────────   ───────────────│    │ Layanan ━━━━━━━━━━━━━ │ │ Harga     ││
│ Salon Melati 4,5  …   Usahanya batal │    │ Potong rambut 45' 120 │ │ [Booking] ││
│ Punya usaha sendiri? Daftarkan usaha │    │ ───────────────────── │ └───────────┘│
└──────────────────────────────────────┘    │ Ulasan ━━━━━━━━━━━━━━ │ Lokasi, jam  │
                                            │                       │ buka, aturan │
                                            └───────────────────────┴──────────────┘

BOOK  /p/:slug/book
┌──────────────┬───────────────────────┐
│┌ Salon Melati┐ Waktu ━━━━━━━━━ 2 / 4 │
││ Layanan Ubah││ Dengan siapa?        │
││ Waktu       ││ ┌ Desember ┐ Pagi    │
││ Atas nama   ││ │ 25 26 28 │ 09:45   │    BOOKING  /bookings/:id
││ Harga       ││ └──────────┘ 10:30   │    ┌───────────────────────┬──────────────┐
│└─────────────┘│ Daftar tunggu        │    │ ┌ Salon Melati  No 015┐│ Lokasi       │
└──────────────┴───────────────────────┘    │ │ Rabu 6 │ 10:00 LUNAS ││              │
 finished steps are lines on the nota; on   │ │ Atas nama  Budi     ││ Pindah, batal│
 a phone one line each until the last step  │ │ Harga    Rp96.000   ││              │
                                            │ └─────────────────────┘│              │
TODAY  /dashboard  (pink)                   └───────────────────────┴──────────────┘
┌─────────┬────────────────────────────┐
│ Hari ini│ Jumat, 25 Desember  [Catat]│    MY BOOKINGS  /bookings
│ Kalender│ ━━━━━━━━━━━━━━━━━━━━━━━━━━ │    ┌──────────────────────────────────────┐
│ Booking │ 09:00  Tante Lina          │    │ Akan datang  Riwayat  Daftar tunggu  │
│         │ Sekarang 14:20 ─────────── │    │ ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━ │
│ Usaha   │ 15:45  Ibu Ratna           │    │ Sen 28 Des   Konsultasi gigi         │
│ Layanan │        Terima Rp120.000    │    │ 10:00        Klinik Gigi Pratama     │
│ …       │ Besok ━━━━━━━━━━━━━━━━━━━━ │    │ ──────────────────────────────────── │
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

**The nota.** One component, the only framed object on most pages: letterhead with a double line, the red number, lines with a printed label and a value in blue pen, a total under a heavy line. It is the offer on the front page, the quick booking beside a price list, the summary while booking and signing in, the booking itself on both sides, and the receipt. Everything around it is type and lines.

The copies tell the truth: a nota that is being filled in is one sheet. The pink copy shows at its edge from the moment the business has the booking, and not on one that was cancelled or never paid. On the front page it is the glass in the card of colour.

With a discount the nota shows price, discount and total, so that it can be added up.

The stamp is for good news only: LUNAS, TERCATAT, SELESAI. It stands beside the hours, where it is seen without scrolling on a phone. Bad news is said in a sentence.

## Voice

Plain Indonesian as people say it at the counter, and plain English. The existing copy already does this and mostly stays.

- Say the fact and its condition: "Kembali 100% sampai Selasa, 5 Januari pukul 10:00 WIB". What costs money stands where the money is spent.
- A button says what happens: "Booking dan bayar Rp96.000", "Periksa booking", not "Lanjut" or "OK".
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
| `--t-sign` | 900 ms | The signature; its parts are shares of it |
| `--t-run` | 1,100 ms | A pen running along a line while something is on its way |
| `--ease-arrive` | `cubic-bezier(.22,.8,.3,1)` | Things that arrive |
| `--ease-leave` | `cubic-bezier(.5,0,.9,.4)` | Things that leave |
| `--ease-travel` | `cubic-bezier(.5,0,.15,1)` | Things that move from here to there |
| `--ease-press` | `linear(…)`, a spring that overshoots once by 4 % | The stamp |

| Where | What moves | Job | How |
|---|---|---|---|
| Buttons | 1 px down while pressed | feedback | `transform` |
| Tick boxes, switch | The tick one has just made is drawn. Ticks that only inform are there | feedback | `stroke-dashoffset` |
| Nota while booking | The new value is written from left to right; the old one is gone at once | what changed | `clip-path` |
| Steps of a booking | The choice is written on the nota, the next question stands in the place of the old one. The nota stays | what changed | `written` and `opacity` |
| Free times | A time somebody else just took is struck through, then leaves | what changed | `opacity`, a line with `scaleX` |
| List to page | The name of the business moves to its place on the next page; a line of the bookings unfolds into the nota it stands for | keep the place | View Transitions, two shared names. Never two versions of one text at a time |
| Page to page | The old page is gone in 120 ms, the new one is there; no slide. Letterhead, foot bar and register stand still | keep the place | View Transitions on the root |
| Calendars | The next week or month comes from the side it lies on. The old one is gone at once, so turning quickly never waits, and there is never an empty frame | keep the place | `translate` with `@starting-style`, per sheet |
| Questions about costs | The answer unfolds | keep the place | `block-size` of `::details-content`. This is layout, on purpose: what is below has to move, and it is a few lines of text. Behind `@supports` |
| Dialog, phone sheet, menu | The sheet from the foot of the phone, the menu from its button, a dialog on a desk as a second sheet laid on the page | what changed | `transform`, `opacity` with `@starting-style` |
| Loading | Empty lines of the form in the size of what comes; the text appears in them without a shift. The word "Memuat…" after a second | what changed | `opacity` |
| Now line | Moves with the clock, without animation | – | – |

**Signature: the copies part.** When a booking becomes certain (paid, or a free one confirmed), once, on the booking itself:

| ms | |
|---|---|
| 0–180 | The stamp comes down on the white sheet: LUNAS or TERCATAT. The sheet gives by 2 px |
| 220–470 | The white sheet comes loose from the pad: it drops 10 px and turns by less than a degree |
| 340–900 | The pink copy under it slides out to the right and back, until only its edge shows. The sentence "Salon Melati sudah menerima booking ini" stands above it from the start |

What stays still: everything else. What it says: the business has it too. It never blocks: all buttons work from the first frame, leaving the page ends it, and it does not play again on reload.

Rules:

- Only `transform`, `opacity` and `clip-path` move. Exceptions, each small and with a reason: the unfolding answer (above), the stroke of a tick, the fill of the heart, and the frame of a row that grows into a nota, which the browser draws from pictures.
- What is there when a page opens does not fade in. Only answers to an action arrive, and once per visit the two cards and the hour on the front page.
- Everything is native: CSS transitions, `@starting-style`, View Transitions through React Router. No motion library; the one that supplied the old defaults (`tw-animate-css`) is removed.
- Without support for View Transitions or `@starting-style` the change is instant and complete.
- `prefers-reduced-motion`: no movement, no drawing; the stamp and the copies are simply there, and a taken time is struck through without fading.
- Nothing starts hidden waiting for JavaScript or for scrolling, except the free time on the front page, which screen readers have from the start. The largest text of a page is visible from the first paint.

## The front page

One sentence: **a free hour is a thing you can pick up and take.** Every choice on `/` serves it. This page is not paper: it has light, gloss and depth, and the rules above about flat sheets, corners and shadows do not hold here. The other pages keep them.

Colours, three neighbours around the green of the name: `#d8f26a`, `#4fd6a0`, `#5cc3f0`, with ink `#0b2a2a`. Shadows are a dark version of the blue, never black.

| Part | Material | Class |
|---|---|---|
| Page | Light in the corners, a faint grid | `.ls-ground` |
| Header, tabs on a phone, search, "Penilaian tertinggi", owner | Raised card | `.ls-card` |
| The next free hour, the one hero | Colour with a glow of its own | `.ls-color` |
| Service, price and button in it | Glass | `.ls-glass` |
| Fields, rows of businesses | Pressed in, calm | `.ls-well` |
| "Cari", the one main action | Gloss | `.ls-btn` |
| Kinds of business, the active tab | Jelly block | `.ls-icon` |
| "Penilaian tertinggi" as a collection | Two sheets behind the card | `.ls-stack` |
| "Setelah Anda booking" | Night glass, the first step is lit | `.ls-night` |
| "kosong" / "free" in the headline | Italic serif (Fraunces) in a gradient | `.ls-ink` |

- **The object** is an alarm clock, `clock.tsx`. It stands at the real free hour, and the slice on its dial is as long as the appointment.
- The materials are in `frontend/src/styles/living-surface.css`; only its variables may change. What they need here (words on each of them, the dark theme) is in `front-page.css`.
- **The ground is painted twice.** The version in `living-surface.css` works out five gradients for the whole page, which took half a second without a graphics card. `front-page.css` draws the same picture with every light in a box of its own size: first paint 280 ms instead of 840.
- `.ls-tube` and `.ls-dial` are not used: nothing on this page makes progress.
- Dark: near-black with the same lights, raised cards of night glass, and the same card of colour.
- Every text has at least 4.5 : 1 against the pixels behind it.

| Moment | Trigger | What moves | What to notice |
|---|---|---|---|
| 1 | The page opens | Search and the card of colour land, 60 ms apart | Two things to use |
| 2 | There is an hour | The clock comes down and settles | It belongs to this card |
| 3 | The number can be seen | Hands and number run to the hour together, 0.8 s, then the slice opens | The hour, and how long it lasts |
| 4 | 3 is over | One band of light crosses the card, behind words and glass | It can be taken |
| 5 | Pointer or press | The light in the card follows the pointer, the stack fans out, a button sinks and sends out one ring | It gives way |
| 6 | "Ambil jam ini" | The glass travels to the booking page | It is the same nota |

1 to 4 play once per visit (`sessionStorage`) and take under 3 s. Nothing waits for them, and the headline never moves. The movements are in `frontend/src/motion/living-ui.js`.

No free time in two weeks, or no business at all: the same clock, asleep, in the same place, `frontend/src/motion/sleeping-clock.json`, drawn by `frontend/scripts/make-sleeping-clock.mjs`. It breathes twice, 4.8 s, and lies still. The player (`lottie-web`, 46 kB) is loaded only then.

## After the critiques

Two rounds by reviewers who had not seen the work. What they changed, besides many small faults:

| Page | Removed as its weakest decoration | Also |
|---|---|---|
| Home | The three coloured panels "Satu janji, tiga rangkap" | The facts in them are a plain list |
| Search | The green frame around the search form | Results start 190 px higher on a phone |
| Business page | The big average and the bars above a handful of reviews | Prices and reviews before address, hours and rules |
| Booking | The pink copy under a nota nobody has signed | Choosing a day on a phone brings its times into view; the time one already has can be kept |
| Booking detail | The stamp on cancelled, expired and missed bookings | The stamp stands where it is seen |
| My bookings | The short lines after each date, the column "Terkonfirmasi" | The deadline of what is unpaid |
| Today | The column "Terkonfirmasi" | A line where the clock stands; money to collect on site |
| Calendar | The dark pink of closed days | Names are no longer cut, states have a mark |

Suggestion not followed: bringing the nota in only after the first answer (the page would jump).

## Not done

- **E-mails** keep the old teal header. The API renders them, and the API was out of scope.
- **The next free time in search results.** It would be the most useful line in the list. It needs an answer the API does not give: asking for every business by itself would use up the limit of requests per address, which many phones share.
- **Reasons in notifications** run into the next sentence ("Ada tugas luar kota Kami mengembalikan…"). The text comes from the API that way.
- **Photos.** The seed data has none. Pages with photos were checked with generated pictures, not with real ones from a shop.
- **No people were asked.** The critiques came from reviewers, not from customers or owners.
