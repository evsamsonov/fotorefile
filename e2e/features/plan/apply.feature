Feature: Apply and cleanup
  Apply materializes a saved plan; cleanup deletes verified source duplicates.

  Scenario: Copy apply leaves the source unchanged
    Given a directory "camera" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.jpg | photo:a |
    And an empty directory "target"
    And I scanned "camera"
    And I remember snapshot of "camera"
    And I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    When I run "apply"
    Then the command succeeds
    And the output contains "Apply complete:"
    And "camera" is unchanged
    And "target" contains exactly files:
      | path                                                   | content |
      | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg | photo:a |

  Scenario: Move apply relocates files out of the source
    Given a directory "camera" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.jpg | photo:a |
    And an empty directory "target"
    And I scanned "camera"
    And I run "plan --source {camera} --target {target} --mode move --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    When I run "apply"
    Then the command succeeds
    And the output contains "Apply complete:"
    And the file "DCIM/IMG_20190412_143059.jpg" in "camera" does not exist
    And "target" contains exactly files:
      | path                                                   | content |
      | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg | photo:a |

  Scenario: Cleanup deletes verified keep-in-place duplicates
    Given a directory "camera" with files:
      | path       | content |
      | a/same.jpg | photo:x |
      | b/same.jpg | photo:x |
    And an empty directory "target"
    And I scanned "camera"
    And I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    And I run "apply"
    When I run "cleanup --yes"
    Then the command succeeds
    And the output contains "deleted: 1"
    And the file "b/same.jpg" in "camera" does not exist
    And "camera" contains exactly files:
      | path       | content |
      | a/same.jpg | photo:x |
    And "target" contains exactly files:
      | path                 | content |
      | _unsorted/same.jpg   | photo:x |
