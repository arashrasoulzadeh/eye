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
    for (final receipt in [false,true]) {
      for (final enabled in [false,true]) {
        var calls = 0;
        final privacyClient = EyeClient(endpoint:'https://eye.test',apiKey:'key',tenantId:'t',
          queuePath:'${directory.path}/privacy-$receipt-$enabled.json',
          receiptAwareFlush:receipt,collectDeviceInfo:enabled,
          transport:FakeTransport((url,body) async {
            calls++;
            check(url.endsWith('/sessions'),'unexpected privacy request');
            check(jsonEncode(body['device']) == (enabled ? '{"runtime":"flutter"}' : '{}'),'wrong device metadata');
            return jsonResponse({'ID':'s'});
          }));
        check(await privacyClient.ensureSession()=='s','session creation failed');
        check(await privacyClient.ensureSession()=='s' && calls==1,'cached session changed');
      }
    }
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
    final stopReplay = concurrent.startAutoReplay(interval: const Duration(hours: 1));
    try {
      await started.future.timeout(const Duration(seconds: 5));
    } catch (_) {
      release.complete();
      stopReplay();
      rethrow;
    }
    final nextTrack = concurrent.track('second');
    final nextFlush = concurrent.flush();
    release.complete();
    await nextTrack;
    stopReplay();
    check(await nextFlush == 1, 'second flush count');
    check(jsonEncode(names) == '["first","second"]', 'overlap reordered events');
    check((await concurrent.diagnostics()).queuedEvents == 0, 'pending data');

    // Default count-only legacy delivery must snapshot before the first
    // await, including when track is queued behind a blocked flush.
    final legacyEntered = Completer<void>();
    final legacyRelease = Completer<void>();
    final legacySent = <List<dynamic>>[];
    final legacy = EyeClient(
      endpoint:'https://eye.test',apiKey:'key',tenantId:'t',
      queuePath:'${directory.path}/legacy.json',
      transport:FakeTransport((url,body) async {
        if (url.endsWith('/sessions')) return jsonResponse({'ID':'legacy'});
        legacySent.add(jsonDecode(jsonEncode(body['events'])) as List);
        if (legacySent.length == 1) {
          legacyEntered.complete();
          await legacyRelease.future;
          return jsonResponse({},503);
        }
        return jsonResponse({});
      }));
    await legacy.ensureSession();
    await legacy.track('first');
    final failed = rejects(legacy.flush());
    try {
      await legacyEntered.future.timeout(const Duration(seconds:5));
      final p = <String,dynamic>{'nested':{'value':'original'}};
      final d = <String,dynamic>{'nested':['original']};
      final tracked = legacy.track('second',payload:p,dims:d);
      (p['nested'] as Map)['value']='changed';
      (d['nested'] as List)[0]='changed';
      final retryFlush=legacy.flush();
      legacyRelease.complete();
      await failed;
      await tracked;
      check(await retryFlush==2,'legacy retry count');
      check(legacySent.length==2,'legacy overlapping admission');
      check(jsonEncode(legacySent[0][0])==jsonEncode(legacySent[1][0]),'legacy retry identity changed');
      check(legacySent[1][1]['event_name']=='second','legacy retry order');
      check(legacySent[1][1]['payload']['nested']['value']=='original','legacy payload mutated');
      check(legacySent[1][1]['dims']['nested'][0]=='original','legacy dimensions mutated');
      check((await legacy.diagnostics()).queuedEvents==0,'legacy queue not empty');
    } finally {
      if (!legacyRelease.isCompleted) legacyRelease.complete();
      await failed;
    }

    // Optional logical byte and age limits must apply after reopening too.
    var clock = 1000;
    var quotaCalls = 0;
    final quotaTransport = FakeTransport((url,body) async {
      quotaCalls++;
      return jsonResponse({'ID':'s4'});
    });
    EyeClient boundedClient() => EyeClient(
      endpoint:'https://eye.test',apiKey:'key',tenantId:'t',
      queuePath:'${directory.path}/bounded.json',receiptAwareFlush:true,
      maxQueueBytes:600,maxEventAgeMs:100,transport:quotaTransport,nowMs:()=>clock);
    final bounded = boundedClient();
    await bounded.ensureSession();
    await bounded.track('small');
    await bounded.track('huge',payload:{'text':List.filled(1000,'界').join()});
    final bounds = await bounded.diagnostics();
    check(bounds.queuedEvents==1 && bounds.droppedEvents==1,'oversized event evicted fitting data');
    final raw = jsonDecode(await File('${directory.path}/bounded.json').readAsString()) as Map;
    check(raw['events'][0]['event_name']=='small','wrong quota survivor');
    final boundedRestart = boundedClient();
    check((await boundedRestart.diagnostics()).queuedEvents==1,'queue lost after restart');
    clock=1100;
    check(await boundedRestart.flush()==0,'expired event was sent');
    check((await boundedRestart.diagnostics()).droppedEvents==2,'expired drop not counted');
    check(quotaCalls==1,'expiry made network request');

    var admissions = 0;
    var retryClock = 1000;
    final backpressure = FakeTransport((url,body) async {
      if(url.endsWith('/sessions')) return jsonResponse({'ID':'s5'});
      if(url.endsWith('/ingest/receipts')) return jsonResponse({});
      admissions++;
      return EyeResponse(429,'',retryAfter:'60');
    });
    EyeClient retryClient() => EyeClient(
      endpoint:'https://eye.test',apiKey:'key',tenantId:'t',
      queuePath:'${directory.path}/backpressure.json',receiptAwareFlush:true,
      transport:backpressure,nowMs:()=>retryClock);
    final retry = retryClient();
    await retry.ensureSession();
    await retry.track('a');
    await rejects(retry.flush());
    retryClock=2000;
    final retryRestart=retryClient();
    try {
      await retryRestart.flush();
      throw StateError('deferred admission succeeded');
    } on ReceiptRetryDeferredError catch(error) {
      check(error.notBeforeMs==61000,'wrong retry deadline');
    }
    check(admissions==1,'deferred admission reached server');
    check((await retryRestart.diagnostics()).queuedEvents==1,'deferred queue lost');
  } finally {
    await directory.delete(recursive:true);
  }
  print('Eye Flutter receipt contract tests passed');
}
