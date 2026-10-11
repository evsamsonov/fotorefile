Feature: Plan materialization and dry-run
  Creating a plan does not touch disk; dry-run does not save a plan.

  Scenario: Confirmed plan does not modify disk
    Given a directory "camera" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.jpg | photo:a |
    And an empty directory "target"
    And I scanned "camera"
    And I remember snapshot of "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And "camera" is unchanged
    And "target" is empty
    When I run "plan show"
    Then the command succeeds
    And the output contains "Plan #"
    And the output contains "dry-run"

  Scenario: Dry-run does not save a plan
    Given a directory "camera" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.jpg | photo:a |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes --dry-run"
    Then the command succeeds
    And the output contains "not saved"
    And "target" is empty
    When I run "plan show"
    Then the command fails with "no plans"
