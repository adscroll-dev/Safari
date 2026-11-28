// Last-seen subtitle + time-label tests.
//
// Regression: a user with no presence record has last_seen_at =
// 0001-01-01T00:00:00Z, which the DM header used to render as the
// nonsense date "last seen 01/01/01". The subtitle must be empty
// for a never-seen user, and old dates must render in full with a
// 2-digit year ("last seen 01/01/26").
import 'package:flutter_test/flutter_test.dart';
import 'package:vyro/main.dart';

void main() {
  // Saturday 2026-11-28, 17:00 — the reference "now" for every case.
  final now = DateTime(2026, 11, 28, 17, 0);

  group('formatLastSeenSubtitle', () {
    test('never seen (null / zero time / epoch) shows nothing', () {
      expect(formatLastSeenSubtitle(null, now: now), '');
      expect(formatLastSeenSubtitle(DateTime(1, 1, 1), now: now), '');
      expect(formatLastSeenSubtitle(DateTime(1970, 1, 1), now: now), '');
    });

    test('old date renders in full with a 2-digit year', () {
      expect(formatLastSeenSubtitle(DateTime(2026, 1, 1, 4, 43), now: now),
          'last seen 01/01/26');
      expect(formatLastSeenSubtitle(DateTime(2026, 11, 15, 9, 30), now: now),
          'last seen 15/11/26');
    });

    test('today shows the time, yesterday the word', () {
      expect(formatLastSeenSubtitle(DateTime(2026, 11, 28, 4, 43), now: now),
          'last seen 04:43');
      expect(formatLastSeenSubtitle(DateTime(2026, 11, 27, 22, 5), now: now),
          'last seen Yesterday');
    });

    test('within the week shows the weekday', () {
      // 2026-11-25 is a Wednesday.
      expect(formatLastSeenSubtitle(DateTime(2026, 11, 25, 12, 0), now: now),
          'last seen Wed');
    });
  });

  group('safariTimeLabel', () {
    test('today / yesterday / weekday / old date', () {
      expect(safariTimeLabel(DateTime(2026, 11, 28, 4, 43), now: now),
          '04:43');
      expect(safariTimeLabel(DateTime(2026, 11, 27, 22, 5), now: now),
          'Yesterday');
      expect(safariTimeLabel(DateTime(2026, 11, 25, 12, 0), now: now), 'Wed');
      expect(safariTimeLabel(DateTime(2026, 1, 1, 4, 43), now: now),
          '01/01/2026');
    });
  });
}
