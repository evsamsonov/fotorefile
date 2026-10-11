Feature: Folder layout templates
  Layout presets and custom templates control destination directories.

  Background:
    Given a directory "camera" with files:
      | path       | content                  |
      | DCIM/a.jpg | exif:2019:04:12 14:30:59 |
    And an empty directory "target"
    And I scanned "camera"

  Scenario Outline: Layout presets
    When I run "plan --source {camera} --target {target} --mode copy --layout <layout> --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src        | dst              | category |
      | copy | DCIM/a.jpg | <dst>            | dated    |

    Examples:
      | layout          | dst                                      |
      | year            | 2019/2019-04-12_143059_a.jpg             |
      | year-month      | 2019/2019-04/2019-04-12_143059_a.jpg     |
      | year-month-day  | 2019/2019-04/2019-04-12/2019-04-12_143059_a.jpg |
      | {yyyy}/{mm}     | 2019/04/2019-04-12_143059_a.jpg          |
