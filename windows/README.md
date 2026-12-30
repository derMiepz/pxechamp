# Files for Windows Setup

- `wimboot` is the unchanged release binary v2.9.0 of [wimboot](https://github.com/ipxe/wimboot/releases/tag/v2.9.0),
  SHA-256 `5f067ccdc4d084d5bf77b6c853bd0f8402dfc2b4cd1b103d358993ae97fae8e3` (`TestWimboot` checks it).
  Licence: GPL version 2 or later (`wimboot.LICENSE.txt`). Its source is the tag
  [v2.9.0](https://github.com/ipxe/wimboot/tree/v2.9.0) of that repository.
- `winpeshl.ini` and `pxechamp.cmd` are ours: they start setup from the share.
- `unattend.xml` is ours, too: the answer file of Windows Unattended. `drivers.xml` is one that only gives an older Windows its drivers. `zones` has the time zones of Windows by their usual names,
  made from [windowsZones.xml](https://github.com/unicode-org/cldr/blob/release-48/common/supplemental/windowsZones.xml) of the Unicode CLDR.
- `microsoft-root-2011.pem` is the "Microsoft Root Certificate Authority 2011" from
  [Microsoft](https://www.microsoft.com/pki/certs/), SHA-256 fingerprint
  `847DF6A78497943F27FC72EB93F9A637320A02B561D0A91B09E87A7807ED7C61` (`TestUpdateServiceRoot`
  checks it). It is trusted for the update service that `windows-11-pro` asks, for nothing else.
