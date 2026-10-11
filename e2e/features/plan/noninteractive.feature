Feature: Non-interactive plan
  All flags including --yes create a plan without the wizard; missing --yes fails off-TTY.

  Scenario: All flags create a plan without prompts
    Given a directory "camera" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.jpg | photo:a |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the output contains "Plan #"
    And the output contains "created"
    And "camera" is unchanged
    And "target" is empty

  Scenario: Without --yes the non-interactive path is not taken
    Given a directory "camera" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.jpg | photo:a |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir"
    Then the command fails with "Organizing sources"
    When I run "plan show"
    Then the command fails with "no plans"

  Scenario: Plan over two sources deduplicates across them
    Given a directory "diskA" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.jpg | photo:a |
      | DCIM/uniqueA.jpg             | photo:x |
    And a directory "diskB" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.jpg | photo:a |
      | DCIM/uniqueB.jpg             | photo:y |
    And an empty directory "target"
    And I scanned "diskA"
    And I scanned "diskB"
    When I run "plan --source {diskA} --source {diskB} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the output contains "keep-in-place dups: 1"
    And the output contains "category sum:"
