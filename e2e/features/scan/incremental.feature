Feature: Incremental scan
  Unchanged files are skipped; deleted files are marked missing; changed files are reread.

  Scenario: Rescan without changes skips unchanged files
    Given a directory "camera" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.jpg | photo:a |
      | DCIM/IMG_20200615_080910.jpg | photo:b |
    And I scanned "camera"
    When I scanned "camera"
    Then the command succeeds
    And the scan report shows "skipped unchanged" = 2

  Scenario: Deleted file is marked missing and excluded from plan
    Given a directory "camera" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.jpg | photo:a |
      | DCIM/IMG_20200615_080910.jpg | photo:b |
    And an empty directory "target"
    And I scanned "camera"
    When I delete "DCIM/IMG_20200615_080910.jpg" from "camera"
    And I scanned "camera"
    Then the command succeeds
    And the scan report shows "marked missing" = 1
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src                          | dst                                                    | category |
      | copy | DCIM/IMG_20190412_143059.jpg | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg | dated    |

  Scenario: Changed file is reread
    Given a directory "camera" with files:
      | path              | content | mtime               |
      | DCIM/random.jpg   | photo:a | 2021-03-04 10:00:00 |
    And an empty directory "target"
    And I scanned "camera"
    When I change content of "DCIM/random.jpg" in "camera" to "exif:2019:04:12 14:30:59"
    And I scanned "camera"
    Then the command succeeds
    And the scan report shows "skipped unchanged" = 0
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src             | dst                                        | category |
      | copy | DCIM/random.jpg | 2019/2019-04/2019-04-12_143059_random.jpg  | dated    |
