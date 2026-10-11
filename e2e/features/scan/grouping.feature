Feature: Related file grouping
  RAW+JPEG, Live Photo, and sidecars are grouped; same basename in different folders is not.

  Scenario: RAW+JPEG pair is one related group
    Given a directory "camera" with files:
      | path                         | content  |
      | DCIM/IMG_20190412_143059.CR2 | photo:r  |
      | DCIM/IMG_20190412_143059.JPG | photo:j  |
    When I scanned "camera"
    Then the command succeeds
    And the scan report shows "Related file groups" = 1

  Scenario: Sidecar attaches to main file
    Given a directory "camera" with files:
      | path                         | content  |
      | DCIM/IMG_20190412_143059.CR2 | photo:r  |
      | DCIM/IMG_20190412_143059.xmp | bytes:x  |
    When I scanned "camera"
    Then the command succeeds
    And the scan report shows "Related file groups" = 1
    And the scan report shows "sidecars" = 1

  @exiftool
  Scenario: Live Photo HEIC+MOV is one related group
    Given a directory "camera" with files:
      | path            | content                     |
      | live/IMG_1.HEIC | fixture:with_exif.heic      |
      | live/IMG_1.MOV  | fixture:with_createdate.mp4 |
    When I scanned "camera"
    Then the command succeeds
    And the scan report shows "Related file groups" = 1

  Scenario: Same basename in different folders is not glued
    Given a directory "camera" with files:
      | path                           | content |
      | tripA/IMG_20190412_143059.jpg  | photo:a |
      | tripB/IMG_20190412_143059.jpg  | photo:b |
    When I scanned "camera"
    Then the command succeeds
    And the scan report shows "Related file groups" = 0
