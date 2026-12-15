# finex

finex turns the statements you download from your bank into import files for [Spendee](https://www.spendee.com/), a budgeting app. It reads each statement, checks that it adds up against the bank's own printed balances, and writes one Spendee CSV per wallet. Every wallet then matches the bank to the cent, with no hand entry to drift.

finex is a Windows desktop app. It supports several Canadian banks, plus Wise and Wealthsimple. Everything runs on your machine: finex never goes online and never connects to Spendee.

finex is an independent project, not affiliated with Spendee or any bank.

## Supported statements

- RBC Visa statements (PDF)
- RBC chequing downloads (QBO)
- Wise balance statements (CSV)
- Simplii chequing and savings statements (PDF)
- Simplii Visa statements (PDF)
- American Express card statements (PDF)
- Wealthsimple Cash monthly statements (PDF)
- Wealthsimple activities exports (CSV), for TFSA and RRSP accounts

A `.zip` of these statements is accepted too: finex opens it in memory and adds each file in it, up to 500 files and 200 MB unpacked.

## Install

Download the MSI from the [Releases](https://github.com/Mapleia/finex/releases) page and run it. It includes `pdftotext`, so PDF statements work out of the box.

The MSI is not code-signed, so Windows SmartScreen may say "Windows protected your PC" with an "unknown publisher". Choose **More info**, then **Run anyway**.

- **No administrator prompt:** finex installs for your Windows account only.
- **Two folders:** the installer asks where to install finex (default `%LOCALAPPDATA%\Programs\finex`) and where to keep its data: the ledger, backups and logs (default a `data` folder inside the install folder).
- **Fixed once chosen:** upgrades reuse both folders without asking, and there's no setting to move them later.
- **Upgrading** to a new version keeps all your data.
- **Uninstalling deletes finex's ledger, backups, logs and WebView data in the data folder**, and the folder itself if it's then empty. Export to Spendee first. Other files you keep in that folder stay.

## Getting started

1. **Add your wallets.** Add one wallet per bank account in Settings, or use **New wallet from this statement** on the Files screen.
2. **Add statements.** On **Files**, add the statements you downloaded (a `.zip` works too). finex checks that each one adds up, then you **Commit** them.
3. **Pair transfers.** On **Transfers**, confirm the money that moved between your own wallets, so it isn't counted as spending.
4. **Categorize.** On **Categorize**, set categories. Rules and suggestions do most of the repeat work.
5. **Export.** On **Wallets**, **Export** each wallet's CSV.
6. **Import into Spendee.** Import each CSV into the matching Spendee wallet, and set that wallet's starting amount to the value finex shows.

## Privacy

finex makes no network connections. Your data stays in the data folder you chose at install. The only internet involved is you downloading your own statements from your bank.

## Reporting problems

Open an issue on [GitHub Issues](https://github.com/Mapleia/finex/issues). **Never attach real statements or screenshots of them.** Describe the layout instead (which bank, which statement type, what finex said), and use made-up amounts and names in any example.

## Building from source

See [CONTRIBUTING.md](CONTRIBUTING.md) for building, testing, and adding support for a new bank.

## Licence

Copyright (C) 2026 Mapleia. finex is free software: you can redistribute it and/or modify it under the terms of the GNU General Public License as published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version. See [LICENSE](LICENSE). The third-party components in the installer, including the GPL-licensed xpdf `pdftotext`, and their licences are in [THIRD-PARTY-NOTICES.txt](THIRD-PARTY-NOTICES.txt).
