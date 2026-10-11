Feature: Metadata providers
  Prefer exiftool; fall back to native parsing with a clear warning.

  Scenario: Native fallback warns when exiftool is missing
    Given exiftool is not available
    And a directory "camera" with files:
      | path       | content                  |
      | DCIM/a.jpg | exif:2019:04:12 14:30:59 |
    When I scanned "camera"
    Then the command succeeds
    And the output contains "native metadata fallback"
    And an empty directory "target"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src        | dst                                  | category |
      | copy | DCIM/a.jpg | 2019/2019-04/2019-04-12_143059_a.jpg | dated    |

  @exiftool
  Scenario: HEIC date via exiftool
    Given a directory "camera" with files:
      | path          | content               |
      | DCIM/shot.heic | fixture:with_exif.heic |
    And an empty directory "target"
    When I scanned "camera"
    Then the command succeeds
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src           | dst                                     | category |
      | copy | DCIM/shot.heic | 2019/2019-04/2019-04-12_143059_shot.heic | dated |
