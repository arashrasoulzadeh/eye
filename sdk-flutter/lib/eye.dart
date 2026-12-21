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

/// Optional read capability for transports used by player and leaderboard APIs.
abstract class EyeReadTransport {
  Future<EyeResponse> get(String url, Map<String, String> headers);
}

class HttpEyeTransport implements EyeTransport, EyeReadTransport {
  final HttpClient _client;
  final bool _receiptResponseLimit;
  HttpEyeTransport([HttpClient? client, this._receiptResponseLimit = false]) : _client = client ?? HttpClient();

  @override
  Future<EyeResponse> post(String url, Map<String, dynamic> body, Map<String, String> headers) async {
    final request = await _client.postUrl(Uri.parse(url));
    request.followRedirects = false;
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

  @override
  Future<EyeResponse> get(String url, Map<String, String> headers) async {
    final request = await _client.getUrl(Uri.parse(url));
    request.followRedirects = false;
    headers.forEach(request.headers.set);
    request.headers.set(HttpHeaders.acceptHeader, ContentType.json.mimeType);
    final response = await request.close();
    return EyeResponse(response.statusCode, await response.transform(utf8.decoder).join(), retryAfter: response.headers.value(HttpHeaders.retryAfterHeader));
  }
}

class EyePlayer {
  final String id;
  final String key;
  final bool anonymous;
  final bool created;
  const EyePlayer({required this.id, required this.key, required this.anonymous, required this.created});

  factory EyePlayer.fromJson(Map<String, dynamic> json) => EyePlayer(
    id: json['player_id'] as String? ?? '',
    key: json['player_key'] as String? ?? '',
    anonymous: json['anonymous'] as bool? ?? false,
    created: json['created'] as bool? ?? false,
  );
}

class EyeStanding {
  final String playerId;
  final int? rank;
  final double score;
  final int previousRank;
  final int rankChange;
  final bool inTop;
  const EyeStanding({required this.playerId, required this.rank, required this.score, required this.previousRank, required this.rankChange, required this.inTop});

  factory EyeStanding.fromJson(Map<String, dynamic> json) => EyeStanding(
    playerId: json['player_id'] as String? ?? '',
    rank: (json['rank'] as num?)?.toInt(),
    score: (json['score'] as num?)?.toDouble() ?? 0,
    previousRank: (json['previous_rank'] as num?)?.toInt() ?? 0,
    rankChange: (json['rank_change'] as num?)?.toInt() ?? 0,
    inTop: json['in_top'] as bool? ?? false,
  );
}

class EyeStandings {
  final List<EyeStanding> top;
  final EyeStanding? me;
  final int totalPlayers;
  final String period;
  final String leaderboardId;
  final String leaderboardName;
  const EyeStandings({required this.top, required this.me, required this.totalPlayers, required this.period, required this.leaderboardId, required this.leaderboardName});

  factory EyeStandings.fromJson(Map<String, dynamic> json) {
    final board = json['leaderboard'] is Map ? Map<String, dynamic>.from(json['leaderboard'] as Map) : const <String, dynamic>{};
    return EyeStandings(
      top: (json['top'] as List? ?? const []).whereType<Map>().map((row) => EyeStanding.fromJson(Map<String, dynamic>.from(row))).toList(growable: false),
      me: json['me'] is Map ? EyeStanding.fromJson(Map<String, dynamic>.from(json['me'] as Map)) : null,
      totalPlayers: (json['total_players'] as num?)?.toInt() ?? 0,
      period: json['period'] as String? ?? '',
      leaderboardId: board['id'] as String? ?? '',
      leaderboardName: board['name'] as String? ?? '',
    );
  }
}

class EyeRequestException implements Exception {
  final int statusCode;
  final String operation;
  const EyeRequestException(this.operation, this.statusCode);
  @override
  String toString() => 'Eye $operation failed: HTTP $statusCode';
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
  final bool collectDeviceInfo;
  Map<String, dynamic> _state = _empty();
  bool _loaded = false;
  Future<void> _lock = Future.value();

  EyeClient({required String endpoint, required this.apiKey, required this.tenantId, required this.queuePath, this.maxQueueSize = 10000, this.maxQueueBytes, this.maxEventAgeMs, this.receiptAwareFlush = false, this.collectDeviceInfo = true, EyeTransport? transport, int Function()? nowMs})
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
    if (RegExp(r'^\d+$').hasMatch(raw)) {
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
    final response = await transport.post('$endpoint/sessions', {'tenant_id':tenantId,'device':collectDeviceInfo?{'runtime':'flutter'}:<String,dynamic>{}}, {'x-api-key':apiKey});
    if (response.statusCode >= 300) throw StateError('session creation failed: HTTP ${response.statusCode}');
    final data = jsonDecode(response.body) as Map<String,dynamic>;
    final id = data['session_id'] ?? data['ID'] ?? data['id'];
    if (id is! String || id.isEmpty) throw StateError('session creation returned no id');
    await _save({..._state,'sessionId':id});
    return id;
  });

  Uri _playerUri(String path, [Map<String, String> query = const {}]) =>
      Uri.parse('$endpoint/$path').replace(
        queryParameters: {'tenant_id': tenantId, ...query},
      );

  /// Resolves the current session to a player and returns the player bearer key.
  /// Persist that key in the application's private credential store.
  ///
  /// Pass an [identityToken] issued by a trusted tenant backend to resolve a
  /// provider identity. When linking an existing guest, pass its [playerKey]
  /// too; the server may return a replacement key after merging accounts.
  Future<EyePlayer> resolvePlayer({String? playerKey, String? identityToken}) async {
    final sessionId = await ensureSession();
    final key = playerKey?.trim() ?? '';
    final ticket = identityToken?.trim() ?? '';
    final path = key.isNotEmpty && ticket.isNotEmpty ? 'players/link' : 'players/resolve';
    final headers = <String, String>{'x-api-key': apiKey, 'accept': 'application/json'};
    if (key.isNotEmpty) headers['Authorization'] = 'Bearer $key';
    final body = <String, dynamic>{'session_id': sessionId};
    if (ticket.isNotEmpty) body['identity_token'] = ticket;
    final response = await transport.post(
      _playerUri(path).toString(),
      body,
      headers,
    );
    if (response.statusCode < 200 || response.statusCode >= 300) {
      throw EyeRequestException('player resolution', response.statusCode);
    }
    final decoded = jsonDecode(response.body);
    if (decoded is! Map<String, dynamic>) throw const FormatException('invalid player response');
    final player = EyePlayer.fromJson(decoded);
    if (player.id.isEmpty || player.key.isEmpty) throw const FormatException('player response omitted credentials');
    return player;
  }

  /// Loads a leaderboard snapshot for [id]. Flush acknowledgement does not
  /// imply that this snapshot has been refreshed by the server worker.
  Future<EyeStandings> leaderboard(
    String id, {
    String? playerKey,
    int limit = 10,
    String? period,
    bool aroundMe = false,
  }) async {
    if (id.isEmpty || id == '.' || id == '..') throw ArgumentError.value(id, 'id');
    if (limit < 1 || limit > 100) throw ArgumentError.value(limit, 'limit');
    if (transport is! EyeReadTransport) {
      throw StateError('leaderboard requests require a transport with GET support');
    }
    final readTransport = transport as EyeReadTransport;
    final query = <String, String>{'limit': '$limit'};
    if (period != null && period.isNotEmpty) query['period'] = period;
    final path = 'leaderboards/${Uri.encodeComponent(id)}/${aroundMe ? 'around-me' : 'standings'}';
    final headers = <String, String>{'x-api-key': apiKey, 'accept': 'application/json'};
    final key = playerKey?.trim() ?? '';
    if (key.isNotEmpty) headers['Authorization'] = 'Bearer $key';
    final response = await readTransport.get(_playerUri(path, query).toString(), headers);
    if (response.statusCode < 200 || response.statusCode >= 300) {
      throw EyeRequestException('leaderboard request', response.statusCode);
    }
    final decoded = jsonDecode(response.body);
    if (decoded is! Map<String, dynamic>) throw const FormatException('invalid standings response');
    return EyeStandings.fromJson(decoded);
  }

  Future<void> track(String eventName, {Map<String,dynamic> payload = const {}, Map<String,dynamic> dims = const {}}) async {
    if (eventName.trim().isEmpty) throw ArgumentError('event name is required');
    // Capture JSON before the first await so caller mutations cannot change a retry.
    final p = jsonDecode(jsonEncode(payload));
    final d = jsonDecode(jsonEncode(dims));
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

  void Function()? _stopReplay;

  /// Opt-in immediate delivery and periodic retries while the isolate is active.
  /// The returned callback stops future attempts; an active flush may finish.
  void Function() startAutoReplay({Duration interval = const Duration(seconds: 5), void Function(Object error)? onError}) {
    if (interval < const Duration(seconds: 1) || interval > const Duration(hours: 1)) {
      throw ArgumentError('replay interval must be between one second and one hour');
    }
    if (_stopReplay != null) throw StateError('automatic replay already running');
    var stopped = false, active = false;
    Future<void> replay() async {
      if (stopped || active) return;
      active = true;
      try {
        await flush();
      } catch (error) {
        if (!stopped) {
          try { onError?.call(error); } catch (_) { /* observer must not stop delivery */ }
        }
      } finally {
        active = false;
      }
    }
    final timer = Timer.periodic(interval, (_) { unawaited(replay()); });
    late final void Function() stop;
    stop = () {
      stopped = true;
      timer.cancel();
      if (identical(_stopReplay, stop)) _stopReplay = null;
    };
    _stopReplay = stop;
    unawaited(replay());
    return stop;
  }

  Future<EyeDiagnostics> diagnostics() => _withLock(() async {
    await _load();
    await _pruneConfigured();
    return EyeDiagnostics(tenantId:tenantId,sessionId:_state['sessionId'] as String?,queuedEvents:(_state['events'] as List).length,droppedEvents:_state['droppedEvents'] as int,lastFlushAt:_state['lastFlushAt'] as int?,lastError:_state['lastError'] as String?);
  });
}
