## Simplii Visa rows take their sign from their section

*Where:* `internal/parsers/simpliivisa` · *Updated:* 2026-11-28

The Simplii Visa PDF parser (`simplii-visa-pdf`) reads `pdftotext -raw` text. Both the `Your payments` and the `Your new charges and credits` sections print positive amounts, so a row in payments is money in (`+`) and a row in charges is money out (`−`). `Previous balance` and `New balance` are negated into wallet sign, as for every card. Any other line starting with `Your ` ends the current section, and a row outside a known section is an error, so a row under an unknown header never takes the previous section's sign. A `Your ` line with no rows after it, such as a summary label, is harmless. `Detect` claims a file as Content only when its text holds `Simplii` as well as the card number and period, since the `4500` prefix is shared with CIBC cards. Rows have no transaction id, so `SourceID` stays empty. The account is the last four digits of `4500 XXXX XXXX <last4>`; the currency is CAD.

The closing label `New balance`, the row shape `Mon DD Mon DD <description> <amount>` the whole-line section headers, the `Your ` section prefix and the `Simplii` marker are assumed, not checked against a real file. Each one lives in a single named regexp or constant in `simpliivisa.go`.

**Why:** The printed amounts carry no sign, and the section is the only thing on the page that tells a payment from a charge.

## Simplii Visa credits in a section are refused

*Where:* `internal/parsers/simpliivisa` · *Updated:* 2026-11-28

A row amount that is not plain `\d[\d,]*\.\d\d` (a leading `-` or `- `, a trailing `CR`, parentheses) is a parse error that names the line and says credits in this section have not been seen. A balance that is not `$x.xx` is also an error.

**Why:** No sample statement holds a refund or credit, so its printed form and its sign are unknown. Refusing keeps a guessed sign out of the ledger; the debugging note `Simplii Visa row refused: credits in this section have not been seen` says what to do when one turns up.

## Simplii Visa marker glyphs are dropped from descriptions

*Where:* `internal/parsers/simpliivisa` · *Updated:* 2026-11-28

A charge's description may start with a cash-back marker glyph. When the description's first token holds no letter or digit, the parser drops it. The spend-category text stays in the description.

**Why:** The glyph means nothing in Spendee and would break description rules. Splitting off the category column would need its layout, which is not pinned, and v1 does not use bank categories.

## Simplii Visa dates without a year take the closing year

*Where:* `internal/parsers/simpliivisa` · *Updated:* 2026-11-28

Row dates and the period's start print no year. Each takes the closing date's year, minus one when its month is after the closing month, so `December 6 to January 5, 2024` starts on 2023-12-06 and its December rows fall in 2023.

**Why:** The period line prints the year only once, at its end.
