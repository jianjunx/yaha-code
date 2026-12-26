# Symbols

The SVGs and `symbol-icon-theme.json` come from the [Symbols theme](https://github.com/miguelsolorio/vscode-symbols/tree/a405d32cca082d838ad7739b6d0044dea9dbbb79/src).
See [LICENSE-symbols](LICENSE-symbols) for the MIT license.

To update, copy the upstream theme JSON and the SVG files referenced by its
`iconDefinitions`, preserving their relative paths. Run `go test ./internal/kit`
to verify the mappings and SVG parsing.
