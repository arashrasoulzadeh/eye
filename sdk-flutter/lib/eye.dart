import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

class EyeResponse {
  final int statusCode;
  final String body;
  final String? retryAfter;
  EyeResponse(this.statusCode, this.body, {this.retryAfter});
}

abstract class EyeTransport {
  Future<EyeResponse> post(String url, Map<String, dynamic> body, Map<String, String> headers);
}

class HttpEyeTransport implements EyeTransport {
  final HttpClient _client;
  final bool _receiptResponseLimit;
  HttpEyeTransport([HttpClient? client, this._receiptResponseLimit = false]) : _client = client ?? HttpClient();

  @override
  Future<EyeResponse> post(String url, Map<String, dynamic> body, Map<String, String> headers) async {
    final request = await _client.postUrl(Uri.parse(url));
    headers.forEach(request.headers.set);
    request.headers.contentType = ContentType.json;
    request.write(jsonEncode(body));
    final response = await request.close();
    if (_receiptResponseLimit && (url.endsWith('/ingest') || url.endsWith('/ingest/receipts'))) {
      final bytes = <int>[];
      await for (final chunk in response) {
        if (bytes.length + chunk.length > 64 * 1024) throw FormatException('receipt response too large');
        bytes.addAll(chunk);
      }
      return EyeResponse(response.statusCode, utf8.decode(bytes), retryAfter: response.headers.value(HttpHeaders.retryAfterHeader));
    }
    return EyeResponse(response.statusCode, await response.transform(utf8.decoder).join(), retryAfter: response.headers.value(HttpHeaders.retryAfterHeader));
  }
}

class EyeDiagnostics {
  final String tenantId;
  final String? sessionId;
  final int queuedEvents;
  final int droppedEvents;
  final int? lastFlushAt;
  final String? lastError;
  const EyeDiagnostics({required this.tenantId, required this.sessionId, required this.queuedEvents, required this.droppedEvents, required this.lastFlushAt, required this.lastError});
}

class ReceiptRetryDeferredError implements Exception {
  final int notBeforeMs;
  ReceiptRetryDeferredError(this.notBeforeMs);
  @override
  String toString() => 'receipt admission deferred until epoch ms $notBeforeMs';
}

class EyeClient {
  final String endpoint;
  final String apiKey;
  final String tenantId;
  final String queuePath;
  final int maxQueueSize;
  final int? maxQueueBytes;
  final int? maxEventAgeMs;
  final int Function() _nowMs;
  final EyeTransport transport;
  final bool receiptAwareFlush;
  Map<String, dynamic> _state = _empty();
  bool _loaded = false;
  Future<void> _lock = Future.value();

  EyeClient({required String endpoint, required this.apiKey, required this.tenantId, required this.queuePath, this.maxQueueSize = 10000, this.maxQueueBytes, this.maxEventAgeMs, this.receiptAwareFlush = false, EyeTransport? transport, int Function()? nowMs})
      : _nowMs = nowMs ?? (() => DateTime.now().millisecondsSinceEpoch), endpoint = endpoint.replaceFirst(RegExp(r'/+$'), ''), transport = transport ?? HttpEyeTransport(null, receiptAwareFlush) {
    if (maxQueueSize < 1) throw ArgumentError('maxQueueSize must be positive');
    if (maxQueueBytes != null && maxQueueBytes! < 2) throw ArgumentError('maxQueueBytes must be at least 2');
    if (maxEventAgeMs != null && maxEventAgeMs! < 1) throw ArgumentError('maxEventAgeMs must be positive');
  }

  static Map<String,dynamic> _empty() => {'sessionId':null,'events':<dynamic>[],'droppedEvents':0,'lastFlushAt':null,'lastError':null};
  Map<String,String> get _owner => {'endpoint':endpoint,'tenantId':tenantId};

  Future<T> _withLock<T>(Future<T> Function() work) {
    final previous = _lock;
    final release = Completer<void>();
    _lock = release.future;
    return previous.then((_) => work()).whenComplete(() => release.complete());
  }

  Future<void> _load() async {
    if (_loaded) return;
    final file = File(queuePath);
    final state = await file.exists()
        ? jsonDecode(await file.readAsString()) as Map<String,dynamic>
        : {..._empty(),'owner':_owner};
    if (state['events'] is! List) throw StateError('invalid queue file');
    final owner = state['owner'];
    if (owner != null) {
      if (owner is! Map || owner['endpoint'] != endpoint || owner['tenantId'] != tenantId) {
        throw StateError('queue belongs to another endpoint or tenant');
      }
    } else if (state['sessionId'] != null || (state['events'] as List).isNotEmpty) {
      if (receiptAwareFlush) throw StateError('legacy queue has no verified owner; drain with original configuration or clear before opting in');
    } else {
      state['owner'] = _owner;
    }
    _state = state;
    _loaded = true;
  }

  Future<void> _save(Map<String,dynamic> next) async {
    final file = File(queuePath);
    await file.parent.create(recursive:true);
    final temp = File('${file.path}.${pid}.${DateTime.now().microsecondsSinceEpoch}.${Random.secure().nextInt(1 << 31)}.tmp');
    try {
      await temp.writeAsString(jsonEncode(next),flush:true);
      await temp.rename(file.path);
      _state = next;
    } finally {
      if (await temp.exists()) await temp.delete();
    }
  }

  int _bytes(dynamic value) => utf8.encode(jsonEncode(value)).length;

  List<dynamic> _bound(List<dynamic> events) {
    final now = _nowMs();
    final fresh = events.where((event) {
      if (maxEventAgeMs == null) return true;
      final stamp = event['client_ts'];
      return stamp is int && now - stamp < maxEventAgeMs!;
    }).toList();
    final kept = fresh.skip(max(0, fresh.length-maxQueueSize)).toList();
    if (maxQueueBytes == null) return kept;
    var start = kept.length, used = 2;
    while (start > 0) {
      final size = _bytes(kept[start-1]) + (start == kept.length ? 0 : 1);
      if (used + size > maxQueueBytes!) break;
      used += size;
      start--;
    }
    return kept.sublist(start);
  }

  Future<void> _pruneConfigured() async {
    if (maxQueueBytes == null && maxEventAgeMs == null) return;
    final original = _state['events'] as List;
    final kept = _bound(original);
    final dropped = original.length-kept.length;
    if (dropped > 0) await _save({..._state,'events':kept,'droppedEvents':(_state['droppedEvents'] as int)+dropped});
  }

  Future<void> _observeRetryAfter(EyeResponse response) async {
    if (!_transient.contains(response.statusCode)) return;
    final raw = response.retryAfter?.trim() ?? '';
    if (raw.isEmpty) return;
    final now = _nowMs();
    int deadline;
    if (RegExp(r'^\d+ _withLock(() async {
    await _load();
    await _save({..._empty(),'owner':_state['owner'] ?? _owner});
  });

  Future<String> ensureSession() => _withLock(() async {
    await _load();
    final cached = _state['sessionId'] as String?;
    if (cached != null && cached.isNotEmpty) return cached;
    final response = await transport.post('$endpoint/sessions', {'tenant_id':tenantId,'device':{'runtime':'flutter'}}, {'x-api-key':apiKey});
    if (response.statusCode >= 300) throw StateError('session creation failed: HTTP ${response.statusCode}');
    final data = jsonDecode(response.body) as Map<String,dynamic>;
    final id = data['session_id'] ?? data['ID'] ?? data['id'];
    if (id is! String || id.isEmpty) throw StateError('session creation returned no id');
    await _save({..._state,'sessionId':id});
    return id;
  });

  Future<void> track(String eventName, {Map<String,dynamic> payload = const {}, Map<String,dynamic> dims = const {}}) async {
    if (eventName.trim().isEmpty) throw ArgumentError('event name is required');
    // Capture JSON before the first await so caller mutations cannot change a retry.
    final p = receiptAwareFlush || maxQueueBytes != null ? jsonDecode(jsonEncode(payload)) : payload;
    final d = receiptAwareFlush || maxQueueBytes != null ? jsonDecode(jsonEncode(dims)) : dims;
    await _withLock(() async {
      await _load();
      final session = _state['sessionId'];
      if (session is! String || session.isEmpty) throw StateError('call ensureSession first');
      final random = Random.secure();
      final id = List.generate(16, (_) => random.nextInt(256).toRadixString(16).padLeft(2,'0')).join();
      final original = _state['events'] as List;
      final event = {'event_id':id,'session_id':session,'event_name':eventName,'client_ts':_nowMs(),'payload':p,'dims':d};
      final fits = maxQueueBytes == null || _bytes(event) + 2 <= maxQueueBytes!;
      final events = _bound(fits ? [...original,event] : original);
      final dropped = original.length + 1 - events.length;
      await _save({..._state,'events':events,'droppedEvents':(_state['droppedEvents'] as int)+dropped});
    });
  }

  Future<int> flush() => _withLock(() async {
    await _load();
    await _pruneConfigured();
    final events = List<dynamic>.from(_state['events'] as List);
    if (events.isEmpty) return 0;
    try {
      if (receiptAwareFlush) return await _flushReceipts();
      final response = await transport.post('$endpoint/ingest',{'events':events},{'x-api-key':apiKey});
      if (response.statusCode >= 300) throw StateError('ingest failed: HTTP ${response.statusCode}');
      await _save({..._state,'events':<dynamic>[],'lastFlushAt':DateTime.now().millisecondsSinceEpoch,'lastError':null});
      return events.length;
    } catch (error) {
      await _save({..._state,'lastError':error.toString()});
      rethrow;
    }
  });

  static const _maxReceiptBytes = 64 * 1024;
  static const _transient = {408,429,500,502,503,504};

  dynamic _readReceipt(EyeResponse response) {
    if (utf8.encode(response.body).length > _maxReceiptBytes) throw FormatException('receipt response too large');
    return jsonDecode(response.body);
  }

  Future<Set<String>> _confirmed(List<dynamic> events) async {
    final ids = <String>{};
    final identities = <Map<String,String>>[];
    for (final event in events) {
      final id = event['event_id'];
      final session = event['session_id'];
      if (id is! String || session is! String || id.isEmpty || session.isEmpty ||
          utf8.encode(id).length > 1024 || utf8.encode(session).length > 1024 || !ids.add(id)) {
        throw StateError('invalid receipt lookup identities');
      }
      identities.add({'event_id':id,'session_id':session});
    }
    final lookupBody = <String,dynamic>{'events':identities};
    if (utf8.encode(jsonEncode(lookupBody)).length > _maxReceiptBytes) throw StateError('receipt lookup request too large');
    final headers = {'x-api-key':apiKey};
    EyeResponse? response;
    try {
      response = await transport.post('$endpoint/ingest',{'events':events},headers);
      if (response.statusCode == 200) {
        final counts = _readReceipt(response);
        if (counts is Map && counts['accepted'] is int && counts['rejected'] is int &&
            counts['accepted'] == events.length && counts['rejected'] == 0) return ids;
      }
    } catch (_) {
      // Transport failures and unreadable admission success are ambiguous.
    }
    if (response != null) await _observeRetryAfter(response);
    if (response != null && response.statusCode != 200 && !_transient.contains(response.statusCode)) {
      throw StateError('ingest failed: HTTP ${response.statusCode}');
    }
    final lookup = await transport.post('$endpoint/ingest/receipts',lookupBody,headers);
    await _observeRetryAfter(lookup);
    if (lookup.statusCode != 200) throw StateError('receipt lookup failed: HTTP ${lookup.statusCode}');
    final result = _readReceipt(lookup);
    final admitted = result is Map ? result['admitted_event_ids'] : null;
    if (admitted is! List) throw StateError('invalid receipt lookup response');
    final confirmed = <String>{};
    for (final id in admitted) {
      if (id is! String || !ids.contains(id) || !confirmed.add(id)) throw StateError('unexpected or duplicate receipt identity');
    }
    return confirmed;
  }

  Future<int> _flushReceipts() async {
    var total = 0;
    while ((_state['events'] as List).isNotEmpty) {
      final deadline = _state['receiptNotBefore'] as int? ?? 0;
      if (_nowMs() < deadline) throw ReceiptRetryDeferredError(deadline);
      final events = _state['events'] as List;
      var end = 1;
      while (end < events.length && end < 100 && events[end]['session_id'] == events.first['session_id']) { end++; }
      final chunk = events.sublist(0,end);
      final confirmed = await _confirmed(chunk);
      final pending = chunk.where((e) => !confirmed.contains(e['event_id'])).toList();
      await _save({..._state,'events':[...pending,...events.skip(end)]});
      total += confirmed.length;
      if (pending.isNotEmpty) throw StateError('${pending.length} event(s) not confirmed; retained for retry');
      await _pruneConfigured();
    }
    await _save({..._state,'lastFlushAt':DateTime.now().millisecondsSinceEpoch,'lastError':null});
    return total;
  }

  Future<EyeDiagnostics> diagnostics() => _withLock(() async {
    await _load();
    await _pruneConfigured();
    return EyeDiagnostics(tenantId:tenantId,sessionId:_state['sessionId'] as String?,queuedEvents:(_state['events'] as List).length,droppedEvents:_state['droppedEvents'] as int,lastFlushAt:_state['lastFlushAt'] as int?,lastError:_state['lastError'] as String?);
  });
}
).hasMatch(raw)) {
      final seconds = min(int.tryParse(raw) ?? 86400,86400);
      deadline = now + seconds * 1000;
    } else {
      try { deadline = HttpDate.parse(raw).millisecondsSinceEpoch; }
      catch (_) { return; }
    }
    if (deadline > now && deadline > (_state['receiptNotBefore'] as int? ?? 0)) {
      await _save({..._state,'receiptNotBefore':deadline});
    }
  }

  Future<void> clearQueue() => _withLock(() async {
    await _load();
    await _save({..._empty(),'owner':_state['owner'] ?? _owner});
  });

  Future<String> ensureSession() => _withLock(() async {
    await _load();
    final cached = _state['sessionId'] as String?;
    if (cached != null && cached.isNotEmpty) return cached;
    final response = await transport.post('$endpoint/sessions', {'tenant_id':tenantId,'device':{'runtime':'flutter'}}, {'x-api-key':apiKey});
    if (response.statusCode >= 300) throw StateError('session creation failed: HTTP ${response.statusCode}');
    final data = jsonDecode(response.body) as Map<String,dynamic>;
    final id = data['session_id'] ?? data['ID'] ?? data['id'];
    if (id is! String || id.isEmpty) throw StateError('session creation returned no id');
    await _save({..._state,'sessionId':id});
    return id;
  });

  Future<void> track(String eventName, {Map<String,dynamic> payload = const {}, Map<String,dynamic> dims = const {}}) async {
    if (eventName.trim().isEmpty) throw ArgumentError('event name is required');
    // Capture JSON before the first await so caller mutations cannot change a retry.
    final p = receiptAwareFlush ? jsonDecode(jsonEncode(payload)) : payload;
    final d = receiptAwareFlush ? jsonDecode(jsonEncode(dims)) : dims;
    await _withLock(() async {
      await _load();
      final session = _state['sessionId'];
      if (session is! String || session.isEmpty) throw StateError('call ensureSession first');
      final random = Random.secure();
      final id = List.generate(16, (_) => random.nextInt(256).toRadixString(16).padLeft(2,'0')).join();
      final events = [...(_state['events'] as List),{'event_id':id,'session_id':session,'event_name':eventName,'client_ts':DateTime.now().millisecondsSinceEpoch,'payload':p,'dims':d}];
      final dropped = max(0,events.length-maxQueueSize);
      await _save({..._state,'events':events.skip(dropped).toList(),'droppedEvents':(_state['droppedEvents'] as int)+dropped});
    });
  }

  Future<int> flush() => _withLock(() async {
    await _load();
    final events = List<dynamic>.from(_state['events'] as List);
    if (events.isEmpty) return 0;
    try {
      if (receiptAwareFlush) return await _flushReceipts();
      final response = await transport.post('$endpoint/ingest',{'events':events},{'x-api-key':apiKey});
      if (response.statusCode >= 300) throw StateError('ingest failed: HTTP ${response.statusCode}');
      await _save({..._state,'events':<dynamic>[],'lastFlushAt':DateTime.now().millisecondsSinceEpoch,'lastError':null});
      return events.length;
    } catch (error) {
      await _save({..._state,'lastError':error.toString()});
      rethrow;
    }
  });

  static const _maxReceiptBytes = 64 * 1024;
  static const _transient = {408,429,500,502,503,504};

  dynamic _readReceipt(EyeResponse response) {
    if (utf8.encode(response.body).length > _maxReceiptBytes) throw FormatException('receipt response too large');
    return jsonDecode(response.body);
  }

  Future<Set<String>> _confirmed(List<dynamic> events) async {
    final ids = <String>{};
    final identities = <Map<String,String>>[];
    for (final event in events) {
      final id = event['event_id'];
      final session = event['session_id'];
      if (id is! String || session is! String || id.isEmpty || session.isEmpty ||
          utf8.encode(id).length > 1024 || utf8.encode(session).length > 1024 || !ids.add(id)) {
        throw StateError('invalid receipt lookup identities');
      }
      identities.add({'event_id':id,'session_id':session});
    }
    final lookupBody = <String,dynamic>{'events':identities};
    if (utf8.encode(jsonEncode(lookupBody)).length > _maxReceiptBytes) throw StateError('receipt lookup request too large');
    final headers = {'x-api-key':apiKey};
    EyeResponse? response;
    try {
      response = await transport.post('$endpoint/ingest',{'events':events},headers);
      if (response.statusCode == 200) {
        final counts = _readReceipt(response);
        if (counts is Map && counts['accepted'] is int && counts['rejected'] is int &&
            counts['accepted'] == events.length && counts['rejected'] == 0) return ids;
      }
    } catch (_) {
      // Transport failures and unreadable admission success are ambiguous.
    }
    if (response != null && response.statusCode != 200 && !_transient.contains(response.statusCode)) {
      throw StateError('ingest failed: HTTP ${response.statusCode}');
    }
    final lookup = await transport.post('$endpoint/ingest/receipts',lookupBody,headers);
    if (lookup.statusCode != 200) throw StateError('receipt lookup failed: HTTP ${lookup.statusCode}');
    final result = _readReceipt(lookup);
    final admitted = result is Map ? result['admitted_event_ids'] : null;
    if (admitted is! List) throw StateError('invalid receipt lookup response');
    final confirmed = <String>{};
    for (final id in admitted) {
      if (id is! String || !ids.contains(id) || !confirmed.add(id)) throw StateError('unexpected or duplicate receipt identity');
    }
    return confirmed;
  }

  Future<int> _flushReceipts() async {
    var total = 0;
    while ((_state['events'] as List).isNotEmpty) {
      final events = _state['events'] as List;
      var end = 1;
      while (end < events.length && end < 100 && events[end]['session_id'] == events.first['session_id']) { end++; }
      final chunk = events.sublist(0,end);
      final confirmed = await _confirmed(chunk);
      final pending = chunk.where((e) => !confirmed.contains(e['event_id'])).toList();
      await _save({..._state,'events':[...pending,...events.skip(end)]});
      total += confirmed.length;
      if (pending.isNotEmpty) throw StateError('${pending.length} event(s) not confirmed; retained for retry');
    }
    await _save({..._state,'lastFlushAt':DateTime.now().millisecondsSinceEpoch,'lastError':null});
    return total;
  }

  Future<EyeDiagnostics> diagnostics() => _withLock(() async {
    await _load();
    return EyeDiagnostics(tenantId:tenantId,sessionId:_state['sessionId'] as String?,queuedEvents:(_state['events'] as List).length,droppedEvents:_state['droppedEvents'] as int,lastFlushAt:_state['lastFlushAt'] as int?,lastError:_state['lastError'] as String?);
  });
}
