# finex

finex turns the statements you download from your bank into import files for [Spendee](https://www.spendee.com/), a budgeting app. It reads each statement, checks that it adds up against the bank's own printed balances, and writes one Spendee CSV per wallet. Every wallet then matches the bank to the cent, with no hand entry to drift.

finex is a Windows desktop app. It supports several Canadian banks, plus Wise and Wealthsimple. Everything runs on your machine: finex never goes online and never connects to Spendee.

finex is an independent project, not affiliated with Spendee or any bank.

## Install

Download the MSI from the [Releases](https://github.com/Mapleia/finex/releases) page and run it. **Uninstalling deletes finex's ledger**, so export to Spendee first.

## Documentation

The [wiki](https://github.com/Mapleia/finex/wiki) has the user guide:

- [Install and uninstall](https://github.com/Mapleia/finex/wiki/Install-and-uninstall)
- [Getting started](https://github.com/Mapleia/finex/wiki/Getting-started)
- [Supported statements](https://github.com/Mapleia/finex/wiki/Supported-statements)
- [Troubleshooting](https://github.com/Mapleia/finex/wiki/Troubleshooting)

## Privacy

finex makes no network connections. Your data stays in the data folder you chose at install. The only internet involved is you downloading your own statements from your bank.

## Reporting problems

Open an issue on [GitHub Issues](https://github.com/Mapleia/finex/issues). **Never attach real statements or screenshots of them**; see [Troubleshooting](https://github.com/Mapleia/finex/wiki/Troubleshooting#reporting-a-problem) for what to include instead.

## Building from source

See [CONTRIBUTING.md](CONTRIBUTING.md) for building, testing, and adding support for a new bank.

## Licence

Copyright (C) 2026 Mapleia. finex is free software: you can redistribute it and/or modify it under the terms of the GNU General Public License as published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version. See [LICENSE](LICENSE). The third-party components in the installer, including the GPL-licensed xpdf `pdftotext`, and their licences are in [THIRD-PARTY-NOTICES.txt](THIRD-PARTY-NOTICES.txt).
