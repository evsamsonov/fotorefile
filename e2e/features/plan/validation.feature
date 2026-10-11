Feature: Plan validation against the target
  Unwritable targets fail; insufficient free space fails in non-interactive mode.

  Scenario: Unwritable target is rejected
    Given a directory "camera" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.jpg | photo:a |
    And an empty directory "readonly-parent"
    And directory "readonly-parent" is not writable
    And I scanned "camera"
    When I run "plan --source {camera} --target {readonly-parent}/nested --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command fails
    And the output contains "target"

  @small-disk
  Scenario: Not enough free space fails non-interactively
    # Target lives on a 1 MiB tmpfs (E2E_SMALL_DISK); payload must exceed that.
    Given a directory "camera" with files:
      | path          | content       |
      | DCIM/big1.jpg | pad:400000#1  |
      | DCIM/big2.jpg | pad:400000#2  |
      | DCIM/big3.jpg | pad:400000#3  |
      | DCIM/big4.jpg | pad:400000#4  |
    And an empty directory "small-target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {small-target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command fails with "free space"
