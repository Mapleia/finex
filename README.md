# finex

finex brings the statements you download from your banks together in one place, checks them, and exports them to your budgeting app or a spreadsheet. It compares each statement with the balances the bank printed and flags any that don't add up.

It exports:

- **Import files for a budgeting app**, one CSV per wallet: [Spendee](https://www.spendee.com/) or [YNAB](https://www.ynab.com/).
- **One spreadsheet file** (CSV) with every transaction from every account, to use in Excel or Google Sheets.

finex is a Windows desktop app. It supports several Canadian banks, plus Wise and Wealthsimple. Everything runs on your machine: finex never goes online and never connects to your bank or budgeting app.

finex is an independent project, not affiliated with Spendee, YNAB or any bank.

## Install

Download the MSI from the [Releases](https://github.com/Mapleia/finex/releases) page and run it. **Uninstalling deletes finex's ledger**, so export what you need first.

## Documentation

The [wiki](https://github.com/Mapleia/finex/wiki) has the user guide:

- [Install and uninstall](https://github.com/Mapleia/finex/wiki/Install-and-uninstall)
- [Getting started](https://github.com/Mapleia/finex/wiki/Getting-started)
- [Exporting](https://github.com/Mapleia/finex/wiki/Exporting)
- [Supported statements](https://github.com/Mapleia/finex/wiki/Supported-statements)
- [Troubleshooting](https://github.com/Mapleia/finex/wiki/Troubleshooting)

## Privacy

finex makes no network connections. Your data stays in the data folder you chose at install. The only internet involved is you downloading your own statements from your bank.

## Reporting problems

Open an issue on [GitHub Issues](https://github.com/Mapleia/finex/issues). **Never attach real statements or screenshots of them**; see [Troubleshooting](https://github.com/Mapleia/finex/wiki/Troubleshooting#reporting-a-problem) for what to include instead.

## Your bank or budgeting app isn't supported?

[Open an issue](https://github.com/Mapleia/finex/issues) naming it, or add it yourself: [CONTRIBUTING.md](CONTRIBUTING.md) explains how. Until a missing app is added, you can rework the spreadsheet file into the layout it needs.

## Building from source

See [CONTRIBUTING.md](CONTRIBUTING.md) for building and testing.

## Licence

Copyright (C) 2026 Mapleia. finex is free software: you can redistribute it and/or modify it under the terms of the GNU General Public License as published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version. See [LICENSE](LICENSE). The third-party components in the installer, including the GPL-licensed xpdf `pdftotext`, and their licences are in [THIRD-PARTY-NOTICES.txt](THIRD-PARTY-NOTICES.txt).
