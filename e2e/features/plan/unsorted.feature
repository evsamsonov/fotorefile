Feature: Unreliable date policy
  Default uses mtime as date; unsorted-dir and unsorted-parent park unreliable
  files under _unsorted/ without fabricating a capture date.

  Scenario: unsorted-dir places files under _unsorted/
    Given a directory "camera" with files:
      | path             | content | mtime               |
      | DCIM/random.jpg  | photo:a | 2021-03-04 10:00:00 |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src            | dst                    | category |
      | copy | DCIM/random.jpg | _unsorted/random.jpg  | unsorted |

  Scenario: unsorted-parent keeps the source folder
    Given a directory "camera" with files:
      | path            | content | mtime               |
      | DCIM/random.jpg | photo:a | 2021-03-04 10:00:00 |
      | root.jpg        | photo:b | 2021-03-04 11:00:00 |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-parent --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src             | dst                        | category |
      | copy | DCIM/random.jpg | _unsorted/DCIM/random.jpg  | unsorted |
      | copy | root.jpg        | _unsorted/camera/root.jpg  | unsorted |

  Scenario: use-mtime-as-date lays out by mtime
    Given a directory "camera" with files:
      | path             | content | mtime               |
      | DCIM/random.jpg  | photo:a | 2021-03-04 10:00:00 |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy use-mtime-as-date --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src             | dst                                         | category |
      | copy | DCIM/random.jpg | 2021/2021-03/2021-03-04_100000_random.jpg   | dated    |
