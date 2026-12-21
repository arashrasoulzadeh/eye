import 'dart:convert';
import 'dart:io';

import 'package:eye_sdk/eye.dart';

void check(bool value, String message) {
  if (!value) throw StateError(message);
}

class LeaderboardTransport implements EyeTransport, EyeReadTransport {
  final requests = <({String method, String url, Map<String, dynamic>? body, Map<String, String> headers})>[];

  @override
  Future<EyeResponse> post(String url, Map<String, dynamic> body, Map<String, String> headers) async {
    requests.add((method: 'POST', url: url, body: body, headers: Map.of(headers)));
    final path = Uri.parse(url).path;
    if (path.endsWith('/sessions')) return EyeResponse(201, '{"session_id":"session-1"}');
    if (path.endsWith('/players/link')) return EyeResponse(200, '{"player_id":"bazaar-player","player_key":"new-key","anonymous":false,"created":false}');
    if (path.endsWith('/players/resolve')) return EyeResponse(200, '{"player_id":"guest-player","player_key":"guest-key","anonymous":true,"created":true}');
    throw StateError('unexpected POST $url');
  }

  @override
  Future<EyeResponse> get(String url, Map<String, String> headers) async {
    requests.add((method: 'GET', url: url, body: null, headers: Map.of(headers)));
    return EyeResponse(200, jsonEncode({
      'top': [{'player_id': 'other-player', 'rank': 1, 'score': 10, 'rank_change': 0, 'in_top': true}],
      'me': {'player_id': 'guest-player', 'rank': null, 'score': 0, 'rank_change': 0, 'in_top': false},
      'total_players': 1,
      'period': 'all',
      'leaderboard': {'id': 'board-id', 'name': 'Game'},
    }));
  }
}

Future<void> main() async {
  final directory = await Directory.systemTemp.createTemp('eye-leaderboard');
  final transport = LeaderboardTransport();
  final client = EyeClient(
    endpoint: 'https://eye.test/api',
    apiKey: 'tenant-key',
    tenantId: 'tenant',
    queuePath: '${directory.path}/queue.json',
    transport: transport,
  );
  try {
    final guest = await client.resolvePlayer();
    check(guest.id == 'guest-player' && guest.key == 'guest-key' && guest.anonymous, 'guest resolution failed');
    final initial = transport.requests.last;
    check(Uri.parse(initial.url).path == '/api/players/resolve', 'resolve used wrong endpoint');
    check(initial.body?['session_id'] == 'session-1', 'resolve omitted current session');
    check(initial.headers['x-api-key'] == 'tenant-key', 'resolve omitted tenant key');

    final standings = await client.leaderboard('game', playerKey: guest.key);
    check(standings.me != null && standings.me!.score == 0 && standings.me!.rank == null, 'unranked player response was lost');
    check(standings.totalPlayers == 1 && standings.leaderboardName == 'Game', 'standings metadata was lost');
    final read = transport.requests.last;
    final uri = Uri.parse(read.url);
    check(uri.path == '/api/leaderboards/game/standings', 'standings used wrong endpoint');
    check(uri.queryParameters['tenant_id'] == 'tenant' && uri.queryParameters['limit'] == '10', 'standings query is incomplete');
    check(read.headers['Authorization'] == 'Bearer guest-key', 'standings omitted player key');

    final linked = await client.resolvePlayer(playerKey: guest.key, identityToken: 'one-use-ticket');
    check(linked.id == 'bazaar-player' && linked.key == 'new-key' && !linked.anonymous, 'player linking failed');
    final link = transport.requests.last;
    check(Uri.parse(link.url).path == '/api/players/link', 'link used wrong endpoint');
    check(link.body?['identity_token'] == 'one-use-ticket', 'link omitted one-use token');
    check(link.headers['Authorization'] == 'Bearer guest-key', 'link omitted guest key');
    print('Eye Flutter leaderboard contract test passed');
  } finally {
    await directory.delete(recursive: true);
  }
}
