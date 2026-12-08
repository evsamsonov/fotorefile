# Test fixtures

The files under `media/` are small synthetic fixtures created for this
repository. They contain no third-party content and no personal metadata. They
are licensed under the same Apache License 2.0 as the project; see
[../LICENSE](../LICENSE).

All three fixtures report the same capture date:

```text
2019-04-12 14:30:59
```

The filesystem modification time is the checkout time and is not meaningful as
a capture date.

| File | Exercise | Details |
| --- | --- | --- |
| `media/with_exif.jpg` | JPEG EXIF | 8×8 JPEG with `DateTimeOriginal = 2019:04:12 14:30:59`. Used by native JPEG EXIF tests and by `exiftool` provider tests. |
| `media/with_exif.heic` | HEIC EXIF | HEIC container with `DateTimeOriginal = 2019:04:12 14:30:59`. The native provider does not parse the HEIC `meta` box, so without `exiftool` this fixture exercises the reduced-coverage fallback. |
| `media/with_createdate.mp4` | MP4 `CreateDate` / `mvhd` | Minimal ISO-BMFF video with QuickTime `CreateDate = 2019:04:12 14:30:59` and no UTC offset. The native provider reads the same value from the `mvhd` creation time. |

These fixtures are intentionally tiny (hundreds to a few thousand bytes) so they
can live in git. Do not replace them with real photos or videos from a personal
archive, and do not rely on their image content beyond the metadata they carry.
