# Render with: vhs docs/demo.tape
# Requires ./bin/fotorefile (make build). exiftool is optional; the fixtures
# carry EXIF and QuickTime dates that the native parsers also understand.
#
# The demo creates a disposable synthetic tree, scans it, creates a copy plan,
# applies it, and shows the cleanup report without deleting anything.

Output docs/demo.gif

Set Shell "bash"
Set FontSize 16
Set Width 1400
Set Height 820
Set Padding 20
Set TypingSpeed 15ms
Set Framerate 15
Set Theme "Catppuccin Mocha"
Set CursorBlink false

Hide
Type 'PS1="$ "'
Enter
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
Sleep 1500ms

# stderr carries progress and structured logs; hide it to keep the demo readable.
Type '"$FOTO" --db "$DB" scan "$demo/import" 2>/dev/null'
Enter
Sleep 1500ms

Type '"$FOTO" --db "$DB" plan --source "$demo/import" --target "$demo/archive" --mode copy --layout year-month-day --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes 2>/dev/null'
Enter
Sleep 1200ms

Type '"$FOTO" --db "$DB" plan list'
Enter
Sleep 800ms

Type '"$FOTO" --db "$DB" plan show 1'
Enter
Sleep 1500ms

Type '"$FOTO" --db "$DB" apply 1 2>/dev/null'
Enter
Sleep 1200ms

Type 'find "$demo/archive" -type f | sort'
Enter
Sleep 800ms

Type '"$FOTO" --db "$DB" cleanup --dry-run'
Enter
Sleep 1500ms
