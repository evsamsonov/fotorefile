Feature: Capture date priority and filename conventions
  Date sources: EXIF, video container, filename, mtime. Unreliable dates use mtime as date by default.

  Background:
    Given an empty directory "target"

  Scenario: Date from EXIF
    Given a directory "camera" with files:
      | path       | content                        |
      | DCIM/a.jpg | exif:2019:04:12 14:30:59       |
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src        | dst                              | category |
      | copy | DCIM/a.jpg | 2019/2019-04/2019-04-12_143059_a.jpg | dated |

  Scenario: EXIF wins over filename date
    Given a directory "camera" with files:
      | path                         | content                        |
      | DCIM/IMG_20200101_000000.jpg | exif:2019:04:12 14:30:59       |
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src                          | dst                                                | category |
      | copy | DCIM/IMG_20200101_000000.jpg | 2019/2019-04/2019-04-12_143059_IMG_20200101_000000.jpg | dated |

  Scenario: Date from video container
    Given a directory "camera" with files:
      | path          | content                     |
      | DCIM/clip.mp4 | fixture:with_createdate.mp4 |
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src           | dst                                   | category |
      | copy | DCIM/clip.mp4 | 2019/2019-04/2019-04-12_143059_clip.mp4 | dated |

  Scenario: Date from filename
    Given a directory "camera" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.jpg | photo:a |
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src                          | dst                                                    | category |
      | copy | DCIM/IMG_20190412_143059.jpg | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg | dated |

  Scenario: WhatsApp date-only convention
    Given a directory "camera" with files:
      | path                       | content |
      | DCIM/IMG-20190412-WA0001.jpg | photo:a |
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src                          | dst                                                      | category |
      | copy | DCIM/IMG-20190412-WA0001.jpg | 2019/2019-04/2019-04-12_000000_IMG-20190412-WA0001.jpg | dated |

  Scenario: mtime-only date is unreliable
    Given a directory "camera" with files:
      | path                 | content | mtime               |
      | DCIM/random_photo.jpg | photo:a | 2021-03-04 10:00:00 |
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src                   | dst                         | category |
      | copy | DCIM/random_photo.jpg | _unsorted/random_photo.jpg  | unsorted |

  Scenario Outline: Implausible or ambiguous filename dates are rejected
    Given a directory "camera" with files:
      | path   | content | mtime               |
      | <path> | photo:a | 2021-03-04 10:00:00 |
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src    | dst    | category |
      | copy | <path> | <dst>  | unsorted |

    Examples:
      | path                   | dst                         |
      | DCIM/IMG_20304050.jpg  | _unsorted/IMG_20304050.jpg  |
      | DCIM/04122019.jpg      | _unsorted/04122019.jpg      |
      | DCIM/IMG_2019.jpg      | _unsorted/IMG_2019.jpg      |

  Scenario: Zero Unix timestamp EXIF is unreliable
    Given a directory "camera" with files:
      | path       | content                  |
      | DCIM/a.jpg | exif:1970:01:01 00:00:00 |
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src        | dst               | category |
      | copy | DCIM/a.jpg | _unsorted/a.jpg   | unsorted |
    And the output does not contain "1970/"

  Scenario: Future EXIF date is unreliable
    Given a directory "camera" with files:
      | path       | content                  |
      | DCIM/a.jpg | exif:2099:01:01 00:00:00 |
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src        | dst               | category |
      | copy | DCIM/a.jpg | _unsorted/a.jpg   | unsorted |
