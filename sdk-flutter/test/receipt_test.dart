import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'package:eye_sdk/eye.dart';

void check(bool value, String message) {
  if (!value) throw StateError(message);
}
Future<void> rejects(Future<dynamic> future) async {
  try { await future; } catch (_) { return; }
  throw StateError('expected failure');
}
EyeResponse jsonResponse(Object body, [int status = 200]) => EyeResponse(status, jsonEncode(body));

class FakeTransport implements EyeTransport {
  final Future<EyeResponse> Function(String, Map<String, dynamic>) send;
  FakeTransport(this.send);
  @override
  Future<EyeResponse> post(String url, Map<String, dynamic> body, Map<String, String> headers) => send(url, body);
}

Future<void> main() async {
  final directory = await Directory.systemTemp.createTemp('eye-flutter-receipts-');
  try {
    final path = '${directory.path}/queue.json';
    final sent = <List<dynamic>>[];
    final transport = FakeTransport((url, body) async {
      if (url.endsWith('/sessions')) return jsonResponse({'ID':'s'});
      if (url.endsWith('/ingest/receipts')) {
        final ids = (body['events'] as List).map((e) => e['event_id']).toList();
        check(jsonEncode(ids) == jsonEncode(sent.first.map((e) => e['event_id']).toList()), 'lookup identity mismatch');
        return jsonResponse({'admitted_event_ids':[sent.first[1]['event_id']]});
      }
      sent.add(jsonDecode(jsonEncode(body['events'])) as List);
      return sent.length == 1 ? jsonResponse({'accepted':1,'rejected':2}) : jsonResponse({'accepted':sent.last.length,'rejected':0});
    });
    EyeClient client({String tenant = 't', EyeTransport? adapter}) => EyeClient(
      endpoint:'https://eye.test',apiKey:'key',tenantId:tenant,queuePath:path,
      receiptAwareFlush:true,transport:adapter ?? transport);
    final first = client();
    await first.ensureSession();
    final payload = <String,dynamic>{'nested':{'value':'original'}};
    final tracking = first.track('a',payload:payload);
    (payload['nested'] as Map)['value'] = 'mutated';
    await tracking;
    await first.track('b');
    await first.track('c');
    await rejects(first.flush());
    check((await first.diagnostics()).queuedEvents == 2, 'partial receipt lost events');
    final restarted = client();
    check(await restarted.ensureSession() == 's', 'session lost on restart');
    check(await restarted.flush() == 2, 'wrong retry count');
    check(jsonEncode(sent[1]) == jsonEncode([sent[0][0],sent[0][2]]), 'wire replay changed');
    check(sent[0][0]['payload']['nested']['value'] == 'original', 'payload was mutated');
    await rejects(client(tenant:'other').diagnostics());
    await restarted.clearQueue();
    check((await restarted.diagnostics()).sessionId == null, 'session not cleared');
    await rejects(client(tenant:'other').diagnostics());

    // Invalid receipts must leave the entire unresolved chunk untouched.
    final malformed = client(adapter:FakeTransport((url,body) async {
      if (url.endsWith('/sessions')) return jsonResponse({'ID':'s2'});
      if (url.endsWith('/ingest/receipts')) return jsonResponse({'admitted_event_ids':['foreign']});
      return jsonResponse({},503);
    }));
    await malformed.ensureSession();
    await malformed.track('x');
    await rejects(malformed.flush());
    check((await malformed.diagnostics()).queuedEvents == 1, 'foreign receipt deleted data');
    await malformed.clearQueue();

    final started = Completer<void>();
    final release = Completer<void>();
    final names = <String>[];
    final concurrent = client(adapter:FakeTransport((url,body) async {
      if (url.endsWith('/sessions')) return jsonResponse({'ID':'s3'});
      final events = body['events'] as List;
      names.add(events.first['event_name'] as String);
      if (names.length == 1) { started.complete(); await release.future; }
      return jsonResponse({'accepted':events.length,'rejected':0});
    }));
    await concurrent.ensureSession();
    await concurrent.track('first');
    final flushing = concurrent.flush();
    await started.future;
    final nextTrack = concurrent.track('second');
    final nextFlush = concurrent.flush();
    release.complete();
    check(await flushing == 1, 'first flush count');
    await nextTrack;
    check(await nextFlush == 1, 'second flush count');
    check(jsonEncode(names) == '["first","second"]', 'overlap reordered events');
    check((await concurrent.diagnostics()).queuedEvents == 0, 'pending data');
  } finally {
    await directory.delete(recursive:true);
  }
  print('Eye Flutter receipt contract tests passed');
}
