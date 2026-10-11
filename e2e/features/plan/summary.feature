Feature: Plan summary
  After creating a plan the summary shows id, parameters, category breakdown, space, and next steps.

  Scenario: Summary after plan creation
    Given a directory "camera" with files:
      | path                         | content | mtime               |
      | DCIM/IMG_20190412_143059.jpg | photo:a |                     |
      | noisy/random.jpg             | photo:b | 2021-03-04 10:00:00 |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the output contains "Plan #"
    And the output contains "organize:"
    And the output contains "archive:"
    And the output contains "mode=copy"
    And the output contains "dated structure:"
    And the output contains "_unsorted/:"
    And the output contains "not copied:"
    And the output contains "category sum:"
    And the output contains "name collisions:"
    And the output contains "Space: need"
    And the output contains "available"
    And the output contains "plan show"
    And the output contains "apply"

  Scenario: Category sum equals total files
    Given a directory "camera" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.jpg | photo:a |
      | DCIM/IMG_20200615_080910.jpg | photo:a |
      | other/unique.jpg             | photo:c |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the output contains "total files=3"
    And the output shows "category sum" = 3
