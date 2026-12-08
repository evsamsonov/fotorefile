# Render with: vhs docs/demo.tape
# Requires ./bin/fotorefile (make build). exiftool is optional; the fixtures
# carry EXIF and QuickTime dates that the native parsers also understand.
#
# The demo creates a disposable synthetic tree, scans it, creates a copy plan,
# applies it, and shows the cleanup report without deleting anything.

Output docs/demo.gif

Set Shell "bash"
Set FontSize 18
Set Width 1500
Set Height 900
Set Padding 24
Set TypingSpeed 35ms
Set Theme "Catppuccin Mocha"
Set Prompt "❯ "

Hide
Type 'repo=$PWD'
Enter
Type 'demo=$(mktemp -d)'
Enter
Type 'mkdir -p "$demo/import" "$demo/archive"'
Enter
Type 'cp testdata/media/with_exif.jpg "$demo/import/IMG_20190412_143059.jpg"'
Enter
Type 'cp testdata/media/with_exif.jpg "$demo/import/IMG_20190412_143059_copy.jpg"'
Enter
Type 'cp testdata/media/with_createdate.mp4 "$demo/import/clip.mp4"'
Enter
Type 'cp testdata/media/with_exif.heic "$demo/import/photo.heic"'
Enter
Type 'export FOTO="$repo/bin/fotorefile"'
Enter
Type 'export DB="$demo/state.sqlite"'
Enter
Type 'clear'
Enter
Show

Type '"$FOTO" --version'
Enter
Sleep 1200ms

Type '"$FOTO" --db "$DB" scan "$demo/import"'
Enter
Sleep 2s

Type '"$FOTO" --db "$DB" plan --source "$demo/import" --target "$demo/archive" --mode copy --layout year-month-day --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes'
Enter
Sleep 2s

Type '"$FOTO" --db "$DB" plan list'
Enter
Sleep 1500ms

Type '"$FOTO" --db "$DB" plan show 1'
Enter
Sleep 2s

Type '"$FOTO" --db "$DB" apply 1'
Enter
Sleep 2s

Type 'find "$demo/archive" -type f | sort'
Enter
Sleep 1500ms

Type '"$FOTO" --db "$DB" cleanup --dry-run'
Enter
Sleep 2s
