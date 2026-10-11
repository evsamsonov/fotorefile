Feature: Plan export
  plan export writes a TSV of operations without changing disk or plan state.

  Scenario: Export plan as TSV to stdout
    Given a directory "camera" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.jpg | photo:a |
    And an empty directory "target"
    And I scanned "camera"
    And I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    When I run "plan export"
    Then the command succeeds
    And the output contains "src"
    And the output contains "dst"
    And the output contains "op"
    And the output contains "category"
    And the output contains "DCIM/IMG_20190412_143059.jpg"
    And the output contains "dated"

  Scenario: Export to a file leaves plan and disk unchanged
    Given a directory "camera" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.jpg | photo:a |
    And an empty directory "target"
    And I scanned "camera"
    And I remember snapshot of "camera"
    And I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    When I run "plan export -o {root}/ops.tsv"
    Then the command succeeds
    And the file "{root}/ops.tsv" contains "src	dst	op	category"
    And the file "{root}/ops.tsv" contains "DCIM/IMG_20190412_143059.jpg"
    And the file "{root}/ops.tsv" contains "dated"
    And "camera" is unchanged
    And "target" is empty
    When I run "plan show"
    Then the command succeeds
    And the output contains "Plan #"
