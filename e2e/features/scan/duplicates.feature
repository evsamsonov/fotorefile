Feature: Duplicate detection during scan
  Duplicates require identical full content; they are visible in the scan report and plan.

  Scenario: Duplicates inside one source
    Given a directory "camera" with files:
      | path              | content  |
      | dupA/same.jpg     | photo:x  |
      | dupB/same_copy.jpg | photo:x |
      | other/unique.jpg  | photo:y  |
    When I scanned "camera"
    Then the command succeeds
    And the output contains "Potential duplicates: 2 files in 1 groups"

  Scenario: Duplicates across sources produce one canonical copy in a joint plan
    Given a directory "diskA" with files:
      | path      | content |
      | a/same.jpg | photo:x |
    And a directory "diskB" with files:
      | path      | content |
      | b/same.jpg | photo:x |
    And an empty directory "target"
    And I scanned "diskA"
    And I scanned "diskB"
    When I run "plan --source {diskA} --source {diskB} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the output contains "keep-in-place dups: 1"
    And the plan contains exactly:
      | op       | src       | dst                   | category |
      | copy     | a/same.jpg | _unsorted/same.jpg   | unsorted |
      | skip_dup | b/same.jpg |                       | skip_dup |

  Scenario: Same size different content is not a duplicate
    Given a directory "camera" with files:
      | path     | content |
      | a/one.jpg | photo:a |
      | b/two.jpg | photo:b |
    When I scanned "camera"
    Then the command succeeds
    And the output contains "Potential duplicates: 0 files in 0 groups"
