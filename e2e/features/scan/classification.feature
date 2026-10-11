Feature: Media classification by extension
  Only media extensions are scanned; comparison is case-insensitive.

  Scenario: Non-media files are skipped
    Given a directory "camera" with files:
      | path                         | content     |
      | docs/report.pdf              | bytes:pdf   |
      | docs/archive.zip             | bytes:zip   |
      | DCIM/IMG_20190412_143059.jpg | photo:a     |
    And an empty directory "target"
    When I scanned "camera"
    Then the command succeeds
    And the scan report shows "skipped non-media" = 2
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src                          | dst                                                | category |
      | copy | DCIM/IMG_20190412_143059.jpg | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg | dated |

  Scenario: Uppercase extension is classified as photo
    Given a directory "camera" with files:
      | path          | content    |
      | DCIM/IMG_1234.JPG | photo:a |
    And an empty directory "target"
    When I scanned "camera"
    Then the command succeeds
    And the scan report shows "photos" = 1
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src             | dst                            | category  |
      | copy | DCIM/IMG_1234.JPG | _unsorted/IMG_1234.JPG       | unsorted  |

  Scenario: Kind breakdown in scan report
    Given a directory "camera" with files:
      | path                         | content                  |
      | DCIM/IMG_20190412_143059.jpg | photo:jpg                |
      | DCIM/IMG_20190412_143059.CR2 | photo:raw                |
      | DCIM/clip.mp4                | fixture:with_createdate.mp4 |
      | DCIM/IMG_20190412_143059.xmp | bytes:xmp                |
    When I scanned "camera"
    Then the command succeeds
    And the scan report shows "photos" = 1
    And the scan report shows "RAW" = 1
    And the scan report shows "videos" = 1
    And the scan report shows "sidecars" = 1
