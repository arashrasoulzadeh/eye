import 'dart:convert';
import 'dart:io';
import 'package:eye_sdk/eye.dart';

void check(bool ok, String message) { if (!ok) throw StateError(message); }
Future<void> rejects(Future<dynamic> future) async {
  try { await future; } catch (_) { return; }
  throw StateError('expected redirect failure');
}

Future<void> main() async {
  final directory=await Directory.systemTemp.createTemp('eye-redirects');
  final origin=await HttpServer.bind(InternetAddress.loopbackIPv4,0);
  final destination=await HttpServer.bind(InternetAddress.loopbackIPv4,0);
  var received=0, status=302;
  var route='/sessions';
  destination.listen((req) async {
    received++;
    await req.drain<void>();
    req.response.write(jsonEncode({'ID':'foreign','accepted':1,'rejected':0}));
    await req.response.close();
  });
  origin.listen((req) async {
    await req.drain<void>();
    final path=req.uri.path;
    if(path==route){
      req.response.statusCode=status;
      req.response.headers.set(HttpHeaders.locationHeader,'http://127.0.0.1:${destination.port}/destination');
    }else{
      req.response.headers.contentType=ContentType.json;
      req.response.write(jsonEncode(path=='/sessions'?{'ID':'s'}:{'accepted':0,'rejected':1}));
    }
    await req.response.close();
  });
  final http=HttpClient();
  try {
    for(final code in [301,302,303,307,308]){
      status=code;
      for(final aware in [false,true]){
        route='/sessions';
        final client=EyeClient(endpoint:'http://127.0.0.1:${origin.port}',apiKey:'fixture-key',tenantId:'t',
            queuePath:'${directory.path}/$code-$aware.json',receiptAwareFlush:aware,transport:HttpEyeTransport(http,aware));
        await rejects(client.ensureSession());
        route='/ingest';
        check(await client.ensureSession()=='s','wrong session');
        await client.track('event');
        await rejects(client.flush());
        check((await client.diagnostics()).queuedEvents==1,'redirect removed event');
        if(aware){
          route='/ingest/receipts';
          await rejects(client.flush());
          check((await client.diagnostics()).queuedEvents==1,'redirected lookup removed event');
        }
      }
    }
    check(received==0,'redirect reached destination');
  }finally{
    http.close(force:true);
    await origin.close(force:true);
    await destination.close(force:true);
    await directory.delete(recursive:true);
  }
}
