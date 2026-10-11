Feature: Archive reference sources
  Files already present in an archive source are excluded from the plan.

  Scenario: Top-up skips content already in the archive
    Given a directory "archive" with files:
      | path      | content |
      | keep/a.jpg | photo:a |
    And a directory "camera" with files:
      | path                         | content |
      | DCIM/already.jpg             | photo:a |
      | DCIM/IMG_20200615_080910.jpg | photo:b |
    And an empty directory "target"
    And I scanned "archive"
    And I scanned "camera"
    And I remember snapshot of "camera"
    When I run "plan --source {camera} --archive-source {archive} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the output contains "already in archive: 1"
    And "camera" is unchanged
    And the plan contains exactly:
      | op       | src                          | dst                                                    | category           |
      | skip_dup | DCIM/already.jpg             |                                                        | already_in_archive |
      | copy     | DCIM/IMG_20200615_080910.jpg | 2020/2020-06/2020-06-15_080910_IMG_20200615_080910.jpg | dated              |

  Scenario: Archive source files are not organized
    Given a directory "archive" with files:
      | path                         | content |
      | 2019/IMG_20190412_143059.jpg | photo:a |
    And a directory "camera" with files:
      | path                         | content |
      | DCIM/IMG_20200615_080910.jpg | photo:b |
    And an empty directory "target"
    And I scanned "archive"
    And I scanned "camera"
    When I run "plan --source {camera} --archive-source {archive} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src                          | dst                                                    | category |
      | copy | DCIM/IMG_20200615_080910.jpg | 2020/2020-06/2020-06-15_080910_IMG_20200615_080910.jpg | dated    |
    And the output does not contain "2019/IMG_20190412_143059.jpg"
