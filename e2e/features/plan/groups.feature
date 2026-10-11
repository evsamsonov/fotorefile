Feature: Related group integrity in plan
  RAW+JPEG and sidecars stay in one folder with a shared basename stem.

  Scenario: RAW+JPEG pair keeps a shared stem
    Given a directory "camera" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.CR2 | photo:r |
      | DCIM/IMG_20190412_143059.JPG | photo:j |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src                          | dst                                                    | category |
      | copy | DCIM/IMG_20190412_143059.CR2 | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059.cr2 | dated    |
      | copy | DCIM/IMG_20190412_143059.JPG | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg | dated    |

  Scenario: Sidecar follows the main file
    Given a directory "camera" with files:
      | path                         | content |
      | DCIM/IMG_20190412_143059.CR2 | photo:r |
      | DCIM/IMG_20190412_143059.xmp | bytes:x |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src                          | dst                                                    | category |
      | copy | DCIM/IMG_20190412_143059.CR2 | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059.cr2 | dated    |
      | copy | DCIM/IMG_20190412_143059.xmp | 2019/2019-04/2019-04-12_143059_IMG_20190412_143059.xmp | dated    |

  @exiftool
  Scenario: Live Photo stays together
    Given a directory "camera" with files:
      | path            | content                     |
      | live/IMG_1.HEIC | fixture:with_exif.heic      |
      | live/IMG_1.MOV  | fixture:with_createdate.mp4 |
    And an empty directory "target"
    And I scanned "camera"
    When I run "plan --source {camera} --target {target} --mode copy --layout year-month --name datetime-orig --dup-policy keep-in-place --unsorted-policy unsorted-dir --yes"
    Then the command succeeds
    And the plan contains exactly:
      | op   | src             | dst                                      | category |
      | copy | live/IMG_1.HEIC | 2019/2019-04/2019-04-12_143059_IMG_1.heic | dated |
      | copy | live/IMG_1.MOV  | 2019/2019-04/2019-04-12_143059_IMG_1.mov  | dated |
