# Third-party licenses

`fotorefile` itself is licensed under the Apache License 2.0; see [LICENSE](LICENSE)
and [NOTICE](NOTICE). This file lists the third-party Go modules that are
compiled into the `fotorefile` binary or are required by its runtime.

Generated on 2026-12-09 with:

```bash
go run github.com/google/go-licenses@latest report ./cmd/fotorefile
```

The command reports packages reachable from `./cmd/fotorefile`. Test-only
dependencies such as `github.com/stretchr/testify` and
`github.com/cucumber/godog` are not part of the binary and are not listed.

`go-licenses` could not classify `modernc.org/mathutil`, so it was added
manually from its module `LICENSE` (BSD-3-Clause). The license for
`modernc.org/libc` was corrected from the tool's output to BSD-3-Clause after
checking its `LICENSE` file.

| Module | License | License text |
| --- | --- | --- |
| `github.com/atotto/clipboard` | BSD-3-Clause | https://github.com/atotto/clipboard/blob/v0.1.4/LICENSE |
| `github.com/aymanbagabas/go-osc52/v2` | MIT | https://github.com/aymanbagabas/go-osc52/blob/v2.0.1/LICENSE |
| `github.com/catppuccin/go` | MIT | https://github.com/catppuccin/go/blob/v0.3.0/LICENSE |
| `github.com/charmbracelet/bubbles` | MIT | https://github.com/charmbracelet/bubbles/blob/23b8fd6302d7/LICENSE |
| `github.com/charmbracelet/bubbletea` | MIT | https://github.com/charmbracelet/bubbletea/blob/v1.3.6/LICENSE |
| `github.com/charmbracelet/colorprofile` | MIT | https://github.com/charmbracelet/colorprofile/blob/f60798e515dc/LICENSE |
| `github.com/charmbracelet/huh` | MIT | https://github.com/charmbracelet/huh/blob/v1.0.0/LICENSE |
| `github.com/charmbracelet/lipgloss` | MIT | https://github.com/charmbracelet/lipgloss/blob/v1.1.0/LICENSE |
| `github.com/charmbracelet/x/ansi` | MIT | https://github.com/charmbracelet/x/blob/ansi/v0.9.3/ansi/LICENSE |
| `github.com/charmbracelet/x/cellbuf` | MIT | https://github.com/charmbracelet/x/blob/cellbuf/v0.0.13/cellbuf/LICENSE |
| `github.com/charmbracelet/x/exp/strings` | MIT | https://github.com/charmbracelet/x/blob/212f7b056ed0/exp/strings/LICENSE |
| `github.com/charmbracelet/x/term` | MIT | https://github.com/charmbracelet/x/blob/term/v0.2.1/term/LICENSE |
| `github.com/dsoprea/go-exif/v3` | MIT | https://github.com/dsoprea/go-exif/blob/v3.0.1/v3/LICENSE |
| `github.com/dsoprea/go-logging` | MIT | https://github.com/dsoprea/go-logging/blob/b02d349568dd/LICENSE |
| `github.com/dsoprea/go-utility/v2/filesystem` | MIT | https://github.com/dsoprea/go-utility/blob/a3e1774ef349/v2/LICENSE |
| `github.com/dustin/go-humanize` | MIT | https://github.com/dustin/go-humanize/blob/v1.0.1/LICENSE |
| `github.com/go-errors/errors` | MIT | https://github.com/go-errors/errors/blob/v1.4.2/LICENSE.MIT |
| `github.com/gofrs/flock` | BSD-3-Clause | https://github.com/gofrs/flock/blob/v0.13.2/LICENSE |
| `github.com/golang/geo` | Apache-2.0 | https://github.com/golang/geo/blob/740aa86cb551/LICENSE |
| `github.com/google/uuid` | BSD-3-Clause | https://github.com/google/uuid/blob/v1.6.0/LICENSE |
| `github.com/jmoiron/sqlx` | MIT | https://github.com/jmoiron/sqlx/blob/v1.4.0/LICENSE |
| `github.com/lucasb-eyer/go-colorful` | MIT | https://github.com/lucasb-eyer/go-colorful/blob/v1.2.0/LICENSE |
| `github.com/mattn/go-isatty` | MIT | https://github.com/mattn/go-isatty/blob/v0.0.24/LICENSE |
| `github.com/mattn/go-runewidth` | MIT | https://github.com/mattn/go-runewidth/blob/v0.0.16/LICENSE |
| `github.com/mitchellh/hashstructure/v2` | MIT | https://github.com/mitchellh/hashstructure/blob/v2.0.2/LICENSE |
| `github.com/muesli/ansi` | MIT | https://github.com/muesli/ansi/blob/276c6243b2f6/LICENSE |
| `github.com/muesli/cancelreader` | MIT | https://github.com/muesli/cancelreader/blob/v0.2.2/LICENSE |
| `github.com/muesli/termenv` | MIT | https://github.com/muesli/termenv/blob/v0.16.0/LICENSE |
| `github.com/ncruces/go-exiftool` | MIT | https://github.com/ncruces/go-exiftool/blob/v0.4.2/LICENSE |
| `github.com/ncruces/go-strftime` | MIT | https://github.com/ncruces/go-strftime/blob/v1.0.0/LICENSE |
| `github.com/remyoudompheng/bigfft` | BSD-3-Clause | https://github.com/remyoudompheng/bigfft/blob/24d4a6f8daec/LICENSE |
| `github.com/rivo/uniseg` | MIT | https://github.com/rivo/uniseg/blob/v0.4.7/LICENSE.txt |
| `github.com/spf13/cobra` | Apache-2.0 | https://github.com/spf13/cobra/blob/v1.10.2/LICENSE.txt |
| `github.com/spf13/pflag` | BSD-3-Clause | https://github.com/spf13/pflag/blob/v1.0.10/LICENSE |
| `github.com/xo/terminfo` | MIT | https://github.com/xo/terminfo/blob/abceb7e1c41e/LICENSE |
| `golang.org/x/net/context` | BSD-3-Clause | https://cs.opensource.google/go/x/net/+/bcab6841:LICENSE |
| `golang.org/x/sync/errgroup` | BSD-3-Clause | https://cs.opensource.google/go/x/sync/+/v0.21.0:LICENSE |
| `golang.org/x/sys/unix` | BSD-3-Clause | https://cs.opensource.google/go/x/sys/+/v0.49.0:LICENSE |
| `golang.org/x/text` | BSD-3-Clause | https://cs.opensource.google/go/x/text/+/v0.23.0:LICENSE |
| `gopkg.in/yaml.v2` | Apache-2.0 | https://github.com/go-yaml/yaml/blob/v2.4.0/LICENSE |
| `modernc.org/libc` | BSD-3-Clause | https://gitlab.com/cznic/libc/blob/v1.74.4/LICENSE |
| `modernc.org/mathutil` | BSD-3-Clause | https://gitlab.com/cznic/mathutil/blob/v1.7.1/LICENSE |
| `modernc.org/memory` | BSD-3-Clause | https://gitlab.com/cznic/memory/blob/v1.11.0/LICENSE-GO |
| `modernc.org/sqlite` | BSD-3-Clause | https://gitlab.com/cznic/sqlite/blob/v1.57.0/LICENSE |

## Notes

- All Go dependencies above are permissive (Apache-2.0, MIT, BSD-3-Clause).
- The `modernc.org` and `golang.org/x/*` modules include additional copyright
  notices inside their repositories; consult the linked license files.
- This report covers Go modules only, not the separate `exiftool` program.
  `fotorefile` invokes `exiftool` as an external process when it is installed;
  that program's own license (Artistic License or GPL) applies to it separately
  and does not change the license of `fotorefile`.
