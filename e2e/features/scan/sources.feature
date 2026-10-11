Feature: Source registration and management
  Scan registers directories as sources; sources lists and removes them without touching disk.

  Scenario: First scan registers a source
    Given a directory "camera" with files:
      | path                         | content    |
      | DCIM/IMG_20190412_143059.jpg | photo:a    |
    When I scanned "camera"
    And I run "sources"
    Then the command succeeds
    And the sources list contains exactly:
      | path   | files |
      | camera | 1     |

  Scenario: Rescan of the same path does not create a second source
    Given a directory "camera" with files:
      | path                         | content    |
      | DCIM/IMG_20190412_143059.jpg | photo:a    |
    And I scanned "camera"
    When I scanned "camera"
    And I run "sources"
    Then the command succeeds
    And the sources list contains exactly:
      | path   | files |
      | camera | 1     |

  Scenario: Two independent sources
    Given a directory "diskA" with files:
      | path                         | content    |
      | DCIM/IMG_20190412_143059.jpg | photo:a    |
    And a directory "diskB" with files:
      | path                         | content    |
      | DCIM/IMG_20200615_080910.jpg | photo:b    |
    And I scanned "diskA"
    And I scanned "diskB"
    When I run "sources"
    Then the command succeeds
    And the sources list contains exactly:
      | path  | files |
      | diskA | 1     |
      | diskB | 1     |

  Scenario: Removing a source leaves files on disk
    Given a directory "camera" with files:
      | path                         | content    |
      | DCIM/IMG_20190412_143059.jpg | photo:a    |
    And I scanned "camera"
    And I remember snapshot of "camera"
    When I run "sources rm {camera}"
    Then the command succeeds
    And the output contains "Files on disk were not modified"
    And "camera" is unchanged
    When I run "sources"
    Then the command succeeds
    And the output contains "No sources registered"
