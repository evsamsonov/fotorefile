Feature: Archive inventory and top-up
  Archive contents are tracked in the archive inventory; top-up plans use it
  instead of scanning the archive as a reference source.

  Scenario: Top-up skips content already in the archive inventory
    Given a directory "camera1" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.jpg | photo:a |
    And an empty directory "archive"
    And I scanned "camera1"
    When I run "plan --source {camera1} --archive {archive} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    When I run "apply"
    Then the command succeeds

    And I delete directory "camera1"
    Given a directory "camera2" with files:
      | path                         | content |
      | inbox/dup.jpg                | photo:a |
      | inbox/IMG_20200102_030405.jpg| photo:b |
    And I scanned "camera2"
    When I run "plan --source {camera2} --archive {archive} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the output contains "already in archive: 1"
    And the output contains "confirmed by check: 1"
    And the plan contains exactly:
      | op       | src                           | dst                                                      | category           |
      | skip_dup | inbox/dup.jpg                 |                                                          | already_in_archive |
      | copy     | inbox/IMG_20200102_030405.jpg | 2020/2020-01/2020-01-02_030405_IMG_20200102_030405.jpg | dated              |
    When I run "apply"
    Then the command succeeds
    And "archive" contains exactly files:
      | path                                                                  | content |
      | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg                | photo:a |
      | 2020/2020-01/2020-01-02_030405_IMG_20200102_030405.jpg                | photo:b |

  Scenario: Manually added archive file is verified and then deduplicated
    Given a directory "archive" with files:
      | path                                                   | content |
      | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg | photo:a |
    And a directory "camera" with files:
      | path                         | content |
      | DCIM/already.jpg             | photo:a |
      | DCIM/IMG_20200615_080910.jpg | photo:b |
    And I scanned "camera"
    When I run "archive verify {archive}"
    Then the command succeeds
    And the output contains "Added: 1"
    When I run "archive list"
    Then the command succeeds
    And the output contains "ok"
    When I run "plan --source {camera} --archive {archive} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the output contains "already in archive: 1"
    And "camera" is unchanged
    And the plan contains exactly:
      | op       | src                          | dst                                                    | category           |
      | skip_dup | DCIM/already.jpg             |                                                        | already_in_archive |
      | copy     | DCIM/IMG_20200615_080910.jpg | 2020/2020-06/2020-06-15_080910_IMG_20200615_080910.jpg | dated              |

  Scenario: Removed --archive-source fails with a hint
    Given a directory "camera" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.jpg | photo:a |
    And an empty directory "target"
    And an empty directory "archive"
    And I scanned "camera"
    When I run "plan --source {camera} --archive-source {archive} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command fails with "--archive-source was removed"
    And the output contains "--archive <path>"

  Scenario: Occupied archive path gets a counter suffix and existing copies stay in place
    Given a directory "archive" with files:
      | path                                                   | content    |
      | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg | photo:keep |
    And a directory "camera" with files:
      | path                         | content   |
      | DCIM/IMG_20190412_143059.jpg | photo:new |
    When I run "archive verify {archive}"
    Then the command succeeds
    When I change content of "2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg" in "archive" to "photo:changed"
    And I run "archive verify {archive}"
    Then the command succeeds
    And the output contains "Changed: 1"
    And I scanned "camera"
    When I run "plan --source {camera} --archive {archive} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the output contains "archive collisions:"
    And the plan contains exactly:
      | op   | src                          | dst                                                         | category |
      | copy | DCIM/IMG_20190412_143059.jpg | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059_01.jpg  | dated    |
    When I run "apply"
    Then the command succeeds
    And "archive" contains exactly files:
      | path                                                      | content       |
      | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg    | photo:changed |
      | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059_01.jpg | photo:new     |
    And the output does not contain "_conflicts"

  Scenario: File appearing at a planned destination before apply fails one op safely
    Given a directory "camera" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.jpg | photo:a |
      | DCIM/IMG_20190413_143059.jpg | photo:b |
    And an empty directory "archive"
    And I scanned "camera"
    When I run "plan --source {camera} --archive {archive} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    Given a directory "archive" with files:
      | path                                                   | content     |
      | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg | photo:racer |
    When I run "apply"
    Then the command fails with "destination already exists"
    And the output shows "error" = 1
    And the output shows "done" = 1
    And "archive" contains exactly files:
      | path                                                   | content     |
      | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg | photo:racer |
      | 2019/2019-04/2019-04-13_143059_IMG_20190413_143059.jpg | photo:b     |
    And "camera" is unchanged
    And the output does not contain "_conflicts"
    When I delete "2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg" from "archive"
    And I run "apply"
    Then the command succeeds
    And "archive" contains exactly files:
      | path                                                   | content |
      | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg | photo:a |
      | 2019/2019-04/2019-04-13_143059_IMG_20190413_143059.jpg | photo:b |
