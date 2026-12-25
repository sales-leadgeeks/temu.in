# Fonts

Both are under the SIL Open Font License 1.1, without a reserved font name, so they may be cut down and served from here.

- `archivo.woff2`: Archivo by Omnibus-Type, width 75 to 112, weight 400 to 800: what Indonesian and English need.
- `archivo-accents.woff2`: the accented letters of the same face. The browser loads it only when a text has one.
- `numerator.woff2`: Besley by Indestructible Type, semibold, the digits and "No.". Only for the number of a booking.

Made from the files in google/fonts with fonttools:

```bash
fonttools varLib.instancer Archivo.ttf wdth=75:112 wght=400:800 -o A.ttf
pyftsubset A.ttf --unicodes="U+0020-007E,U+00A0,U+00A9,U+00B7,U+00D7,U+2013,U+2014,U+2018,U+2019,U+201C,U+201D,U+2022,U+2026,U+2212" --layout-features='kern,liga,tnum,lnum,calt' --no-hinting --name-IDs='0,1,2,13,14' --flavor=woff2 --output-file=archivo.woff2
pyftsubset A.ttf --unicodes="U+00AB,U+00B0,U+00BB,U+00C0-00D6,U+00D8-00FF,U+0131,U+0152,U+0153,U+201A,U+201E,U+20AC,U+2122" --layout-features='kern,tnum,ccmp,mark' --no-hinting --name-IDs='0,1,2,13,14' --flavor=woff2 --output-file=archivo-accents.woff2
fonttools varLib.instancer Besley.ttf wght=600 -o B.ttf
pyftsubset B.ttf --unicodes="U+0030-0039,U+004E,U+006F,U+0020,U+002E" --layout-features='tnum,lnum,kern' --flavor=woff2 --output-file=numerator.woff2
```
