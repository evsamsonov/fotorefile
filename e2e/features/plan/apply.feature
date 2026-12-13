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

  Scenario: Cleanup refusal leaves files untouched
    Given a directory "camera" with files:
      | path       | content |
      | a/same.jpg | photo:x |
      | b/same.jpg | photo:x |
    And an empty directory "target"
    And I scanned "camera"
    And I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    And I run "apply"
    And I remember snapshot of "camera"
    And I remember snapshot of "target"
    When I run "cleanup" with stdin "n\n"
    Then the command succeeds
    And the output contains "Cleanup cancelled; no files were deleted."
    And the output does not contain "Cleanup delete complete"
    And "camera" is unchanged
    And "target" is unchanged

  Scenario: Cleanup confirmation reads a non-TTY answer
    Given a directory "camera" with files:
      | path       | content |
      | a/same.jpg | photo:x |
      | b/same.jpg | photo:x |
    And an empty directory "target"
    And I scanned "camera"
    And I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    And I run "apply"
    When I run "cleanup" with stdin "yes\n"
    Then the command succeeds
    And the output contains "deleted: 1"
    And the file "b/same.jpg" in "camera" does not exist
    And "camera" contains exactly files:
      | path       | content |
      | a/same.jpg | photo:x |

  Scenario: Cleanup dry run reports without deleting
    Given a directory "camera" with files:
      | path       | content |
      | a/same.jpg | photo:x |
      | b/same.jpg | photo:x |
    And an empty directory "target"
    And I scanned "camera"
    And I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    And I run "apply"
    And I remember snapshot of "camera"
    And I remember snapshot of "target"
    When I run "cleanup --dry-run"
    Then the command succeeds
    And the output contains "ready to delete: 1"
    And the output contains "Dry run: no files were deleted."
    And the output does not contain "Cleanup delete complete"
    And "camera" is unchanged
    And "target" is unchanged

  @small-disk
  Scenario: Apply copy fails when the target runs out of space
    # small-target is a 1 MiB tmpfs (E2E_SMALL_DISK). Plan succeeds while the
    # target is nearly empty; the filler then eats the free space before apply.
    Given a directory "camera" with files:
      | path         | content      |
      | DCIM/big.jpg | pad:350000#a |
    And a directory "small-target" with files:
      | path       | content  |
      | filler.jpg | pad:1000 |
    And I scanned "camera"
    And I run "plan --source {camera} --target {small-target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    When I change content of "filler.jpg" in "small-target" to "pad:900000"
    And I run "apply"
    Then the output contains "no space left on device"
    And "camera" is unchanged
