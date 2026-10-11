Feature: Read errors during scan
  Unreadable files are counted; scan continues for the rest.

  Scenario: Unreadable file does not abort the scan
    Given a directory "camera" with files:
      | path                         | content | mode |
      | DCIM/IMG_20190412_143059.jpg | photo:a |      |
      | DCIM/broken.jpg              | photo:b | 000  |
    And an empty directory "target"
    When I scanned "camera"
    Then the command succeeds
    And the scan report shows "Read errors" = 1
    And the output contains "broken.jpg"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    # Unreadable files are still registered (mtime fallback) so they appear in the plan.
    And the plan contains exactly:
      | op   | src                          | dst                                                    | category |
      | copy | DCIM/IMG_20190412_143059.jpg | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg | dated    |
      | copy | DCIM/broken.jpg              | _unsorted/broken.jpg                                   | unsorted |
