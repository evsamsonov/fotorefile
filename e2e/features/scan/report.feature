Feature: Scan completion report
  The final report shows counters, date sources, duplicates, and a next-step hint.

  Scenario: Final report after scan
    Given a directory "camera" with files:
      | path                         | content | mtime               |
      | DCIM/IMG_20190412_143059.jpg | photo:a |                     |
      | noisy/random_photo.jpg       | photo:b | 2021-03-04 10:00:00 |
    When I scanned "camera"
    Then the command succeeds
    And the output contains "Scan complete:"
    And the output contains "Taken-at sources:"
    And the output contains "Potential duplicates:"
    And the output contains "Read errors:"
    And the output contains "Next: run `fotorefile plan`"

  Scenario: Unreliable dates are visible in the report
    Given a directory "camera" with files:
      | path                   | content | mtime               |
      | noisy/random_photo.jpg | photo:b | 2021-03-04 10:00:00 |
    When I scanned "camera"
    Then the command succeeds
    And the output contains "mtime: 1"
    And the output contains "unreliable → use mtime as date by default"
