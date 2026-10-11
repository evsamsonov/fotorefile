Feature: Filename templates
  Name presets control the destination basename; extensions are lowercased.

  Background:
    Given a directory "camera" with files:
      | path             | content                  |
      | DCIM/IMG_1234.JPG | exif:2019:04:12 14:30:59 |
    And an empty directory "target"
    And I scanned "camera"

  Scenario Outline: Name presets
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name <name> --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src              | dst    | category |
      | copy | DCIM/IMG_1234.JPG | <dst> | dated    |

    Examples:
      | name           | dst                                           |
      | datetime-orig  | 2019/2019-04/2019-04-12_143059_IMG_1234.jpg   |
      | datetime       | 2019/2019-04/2019-04-12_143059.jpg            |
      | orig           | 2019/2019-04/IMG_1234.jpg                     |
