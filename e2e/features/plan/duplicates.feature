Feature: Duplicate policy in plan
  Exactly one canonical copy is planned; copy mode skips others; move can send them to _duplicates/.

  Scenario: Copy mode copies only the canonical
    Given a directory "camera" with files:
      | path        | content |
      | a/same.jpg  | photo:x |
      | b/same.jpg  | photo:x |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op       | src        | dst                  | category |
      | copy     | a/same.jpg | _unsorted/same.jpg   | unsorted |
      | skip_dup | b/same.jpg |                      | skip_dup |

  Scenario: Move with move-to-duplicates sends non-canonical to _duplicates/
    Given a directory "camera" with files:
      | path        | content |
      | a/same.jpg  | photo:x |
      | b/same.jpg  | photo:x |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode move --layout year-month --name datetime-orig --dup-policy move-to-duplicates --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op       | src        | dst                      | category   |
      | move     | a/same.jpg | _unsorted/same.jpg       | unsorted   |
      | move_dup | b/same.jpg | _duplicates/b/same.jpg   | duplicates |

  Scenario: Move with keep-in-place skips non-canonical
    Given a directory "camera" with files:
      | path        | content |
      | a/same.jpg  | photo:x |
      | b/same.jpg  | photo:x |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode move --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op       | src        | dst                | category |
      | move     | a/same.jpg | _unsorted/same.jpg | unsorted |
      | skip_dup | b/same.jpg |                    | skip_dup |

  Scenario: Plan has no delete operations
    Given a directory "camera" with files:
      | path        | content |
      | a/same.jpg  | photo:x |
      | b/same.jpg  | photo:x |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan has no "delete" operations
