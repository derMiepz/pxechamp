# Makers of network cards

`oui.txt.gz` names the maker of a block of MAC addresses, for the page Machines. It is made
by `scripts/oui.sh` (or `go generate ./internal/oui`) from the CSV files (`oui`, `mam`, `oui36`,
`iab`: blocks of 24, 28 and 36 bits) of the Debian package
[ieee-data](https://packages.debian.org/sid/ieee-data) 20260625, SHA-256 of the .deb
`02aa2497d996577615f9cabe68678bf72976560709455abe7dbf5a8f6ae807a3`.

The source is the public listing of the [IEEE Registration Authority](https://standards.ieee.org/products-programs/regauth/).
The package says of it: "IEEE does not assert any copyright in the OUI Public Listing or attempt to
restrict distribution of the listing in any way."

`gen.go` shortens the names: no legal forms (GmbH, Ltd., Inc.) and the usual name of a few
big makers ("ASUSTek COMPUTER INC." is ASUS).
