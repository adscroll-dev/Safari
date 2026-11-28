// Safari mobile local-AI + call bitrate tests.
//
// The assistant, dictionary translation and smart replies are local
// and rule-based (no network, no cloud AI); these tests pin their
// real behaviour, including the honest coverage number. The call
// tests pin the Data Saver enforcement: Opus is capped at 12 kbps in
// the SDP, so a voice call can never negotiate more.
import 'package:flutter_test/flutter_test.dart';
import 'package:vyro/call.dart';
import 'package:vyro/data_saver.dart';
import 'package:vyro/local_ai.dart';

void main() {
  test('Assistant answers a greeting and help in both languages', () {
    final hi = assistantReply('hello');
    expect(hi.text, contains('Hello'));
    final help = assistantReply('help');
    expect(help.text, contains('Safari'));
    final fa = assistantReply('سلام');
    expect(fa.lang, AiLang.fa);
    expect(fa.text, contains('سلام'));
    // Unknown general question: honest fallback, not a made-up answer.
    final other = assistantReply('what is the capital of France?');
    expect(other.text, contains('only know how Safari works'));
  });

  test('Assistant gives specific group, invite and video-call guidance', () {
    final groupEn = assistantReply('How do I create a group?');
    expect(groupEn.text, contains('New group / channel'));
    final groupFa = assistantReply('چطور گروه بسازم؟');
    expect(groupFa.text,
        'برای ساخت گروه، منوی گفت‌وگوی جدید را باز کنید و «ایجاد گروه یا کانال» را بزنید تا روند ساخت گروه باز شود.');

    final inviteEn =
        assistantReply('How do I invite someone with an invite link?');
    expect(inviteEn.text, contains('Join via invite link'));
    expect(inviteEn.text, contains('paste the invite link or code'));
    final inviteFa = assistantReply('چطور کسی را با لینک دعوت کنم؟');
    expect(inviteFa.text,
        'برای پیوستن با دعوت، منوی گفت‌وگوی جدید را باز کنید، «پیوستن با لینک دعوت» را بزنید و لینک یا کد دعوت را وارد کنید.');

    final videoEn = assistantReply('How do I make a video call?');
    expect(videoEn.text, contains('open a direct message'));
    expect(videoEn.text, contains('video-call button'));
    final videoFa = assistantReply('چطور تماس تصویری برقرار کنم؟');
    expect(videoFa.text,
        'برای تماس تصویری، یک گفت‌وگوی دونفره را باز کنید و دکمه تماس تصویری را در سربرگ بزنید.');

    expect(assistantReply('چطور؟').text, contains('می‌توانم در استفاده'));
  });

  test('Dictionary translation EN->FA with coverage', () {
    final tr = translateLocal('hello friend, how are you', AiLang.fa);
    expect(tr.text, contains('سلام'));
    expect(tr.text, contains('دوست'));
    expect(tr.coverage, greaterThan(0.8));
    expect(tr.knownWords, tr.totalWords);
    // Unknown words pass through and lower the coverage honestly.
    final partial = translateLocal('hello zxqwv', AiLang.fa);
    expect(partial.text, contains('zxqwv'));
    expect(partial.coverage, lessThan(1.0));
    // FA -> EN works the other way.
    final back = translateLocal('سلام دوست', AiLang.en);
    expect(back.text, contains('hello'));
    expect(back.text, contains('friend'));
  });

  test('Translation keeps the spaces between words', () {
    // Regression: the old split-on-whitespace + join('') glued the
    // output — "Hello from the live web test — Safari 0.7.15" came
    // out as "سلامازthewebtest—Safari0.7.15".
    final tr = translateLocal(
        'Hello from the live web test — Safari 0.7.15', AiLang.fa);
    expect(tr.text, 'سلام از the live web test — Safari 0.7.15');
    expect(tr.knownWords, 2);
    expect(tr.totalWords, 9);
    // Multiple spaces, newlines and punctuation survive untouched.
    final spaced = translateLocal('Hello   world\nnew line', AiLang.fa);
    expect(spaced.text, 'سلام   world\nجدید line');
    final punct = translateLocal('Hello, world! (test) 0.7.15', AiLang.fa);
    expect(punct.text, 'سلام, world! (test) 0.7.15');
  });

  test('Smart replies match the last message', () {
    expect(smartReplies('hello', AiLang.en).first, contains('Hello'));
    expect(smartReplies('how are you?', AiLang.en).first, contains("I'm good"));
    expect(smartReplies('thank you!', AiLang.en).first,
        contains("You're welcome"));
    expect(smartReplies('سلام', AiLang.fa).first, contains('سلام'));
    expect(smartReplies('', AiLang.en), isEmpty);
  });

  test('Call SDP caps Opus at 12 kbps and video at 150 kbps', () {
    const sdp = 'v=0\r\n'
        'm=audio 9 UDP/TLS/RTP/SAVPF 111\r\n'
        'a=rtpmap:111 opus/48000/2\r\n'
        'a=fmtp:111 minptime=10;useinbandfec=1\r\n'
        'm=video 9 UDP/TLS/RTP/SAVPF 96\r\n'
        'a=rtpmap:96 VP8/90000\r\n';
    final capped = CallController.capSdpBitrates(sdp, video: true);
    expect(capped, contains('maxaveragebitrate=12000'));
    expect(capped, contains('b=AS:12\r\n'));
    expect(capped, contains('b=AS:150\r\n'));
    // No cap is ever added twice.
    final twice = CallController.capSdpBitrates(capped, video: true);
    expect('maxaveragebitrate=12000'.allMatches(twice).length, 1);
  });

  test('Data Saver numbers: voice call 0.09 MB/min, video ~1.1 MB/min', () {
    // 12 kbps = 1.5 KB/s = 0.09 MB/min — far below WhatsApp 0.3-0.5.
    expect(DataSaver.voiceCallMbPerMin, closeTo(0.09, 0.01));
    expect(DataSaver.voiceCallMbPerMin, lessThan(0.15));
    expect(DataSaver.videoCallMbPerMin, closeTo(1.125, 0.01));
    // A 10,000-char text message is ~10 KB, not megabytes.
    expect(DataSaver.mbPerMinute(0), 0);
  });
}
