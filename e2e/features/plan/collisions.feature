Feature: Name collision resolution
  Same-second shots are disambiguated by sub-seconds or counters; case-insensitive collisions count.

  Scenario: Serial shots with sub-seconds get distinct names
    Given a directory "camera" with files:
      | path       | content                               |
      | DCIM/a.jpg | exif:2019:04:12 14:30:59.100#a        |
      | DCIM/b.jpg | exif:2019:04:12 14:30:59.200#b        |
      | DCIM/c.jpg | exif:2019:04:12 14:30:59.300#c        |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the output contains "name collisions:"
    And the plan contains exactly:
      | op   | src        | dst                                    | category |
      | copy | DCIM/a.jpg | 2019/2019-04/2019-04-12_143059.jpg     | dated    |
      | copy | DCIM/b.jpg | 2019/2019-04/2019-04-12_143059_200.jpg | dated    |
      | copy | DCIM/c.jpg | 2019/2019-04/2019-04-12_143059_300.jpg | dated    |

  Scenario: Serial shots without sub-seconds get counter suffixes
    Given a directory "camera" with files:
      | path       | content                         |
      | DCIM/a.jpg | exif:2019:04:12 14:30:59#a      |
      | DCIM/b.jpg | exif:2019:04:12 14:30:59#b      |
      | DCIM/c.jpg | exif:2019:04:12 14:30:59#c      |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the output contains "name collisions:"
    And the plan contains exactly:
      | op   | src        | dst                                   | category |
      | copy | DCIM/a.jpg | 2019/2019-04/2019-04-12_143059.jpg    | dated    |
      | copy | DCIM/b.jpg | 2019/2019-04/2019-04-12_143059_01.jpg | dated    |
      | copy | DCIM/c.jpg | 2019/2019-04/2019-04-12_143059_02.jpg | dated    |

  Scenario: Case-insensitive name collision is resolved
    # Different source folders so case-insensitive filesystems (APFS) keep both files.
    Given a directory "camera" with files:
      | path            | content                  |
      | a/IMG_1234.jpg  | exif:2019:04:12 14:30:59 |
      | b/img_1234.jpg  | exif:2019:04:12 15:00:00 |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src             | dst                          | category |
      | copy | a/IMG_1234.jpg  | 2019/2019-04/IMG_1234.jpg    | dated    |
      | copy | b/img_1234.jpg  | 2019/2019-04/img_1234_01.jpg | dated    |

  Scenario: Related RAW+JPEG pairs keep a shared stem after collision
    Given a directory "camera" with files:
      | path       | content                    |
      | DCIM/a.CR2 | exif:2019:04:12 14:30:59#a |
      | DCIM/a.JPG | exif:2019:04:12 14:30:59#aj |
      | DCIM/b.CR2 | exif:2019:04:12 14:30:59#b |
      | DCIM/b.JPG | exif:2019:04:12 14:30:59#bj |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the output contains "name collisions:"
    And the plan contains exactly:
      | op   | src        | dst                                   | category |
      | copy | DCIM/a.CR2 | 2019/2019-04/2019-04-12_143059.cr2    | dated    |
      | copy | DCIM/a.JPG | 2019/2019-04/2019-04-12_143059.jpg    | dated    |
      | copy | DCIM/b.CR2 | 2019/2019-04/2019-04-12_143059_01.cr2 | dated    |
      | copy | DCIM/b.JPG | 2019/2019-04/2019-04-12_143059_01.jpg | dated    |
