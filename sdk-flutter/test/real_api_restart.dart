import 'dart:convert';
import 'dart:io';
import 'package:eye_sdk/eye.dart';

void check(bool value,String message) { if(!value) throw StateError(message); }

class FaultTransport implements EyeTransport {
  final String phase;
  final File fixture;
  final HttpClient http = HttpClient();
  late final HttpEyeTransport actual = HttpEyeTransport(http,true);
  int admissions=0,lookups=0;

  FaultTransport(this.phase,this.fixture);

  @override
  Future<EyeResponse> post(String url,Map<String,dynamic> body,Map<String,String> headers) async {
    if(url.endsWith('/ingest/receipts')){lookups++;return actual.post(url,body,headers);}
    if(!url.endsWith('/ingest'))return actual.post(url,body,headers);
    admissions++;
    final events=jsonDecode(jsonEncode(body['events'])) as List;
    if(phase=='first'){
      check(events.length==3,'wrong first batch');
      await fixture.writeAsString(jsonEncode(events),flush:true);
      (events[1] as Map).remove('event_name');
      return actual.post(url,{'events':events},headers);
    }
    final original=jsonDecode(await fixture.readAsString()) as List;
    check(jsonEncode(events)==jsonEncode([original[1]]),'replayed event changed');
    final response=await actual.post(url,body,headers);
    check(response.statusCode==200,'real admission failed');
    final counts=jsonDecode(response.body) as Map;
    check(counts['accepted']==1 && counts['rejected']==0,'unexpected admission counts');
    throw const SocketException('injected post-commit disconnect');
  }
}

Future<void> main(List<String> args) async {
  check(args.length==2,'phase and directory required');
  final phase=args[0],dir=args[1];
  final env=Platform.environment;
  final fixture=File('$dir/flutter-original.json');
  final transport=FaultTransport(phase,fixture);
  final client=EyeClient(endpoint:env['EYE_SDK_E2E_URL']!,apiKey:env['EYE_SDK_E2E_KEY']!,
      tenantId:env['EYE_SDK_E2E_TENANT']!,queuePath:'$dir/flutter-queue.json',
      receiptAwareFlush:true,maxQueueBytes:1024*1024,maxEventAgeMs:7*86400000,transport:transport);
  try{
    if(phase=='first'){
      await client.ensureSession();
      for(final name in ['flutter-first','flutter-rejected','flutter-third']){
        await client.track(name,payload:{'marker':name});
      }
      var failed=false;
      try{await client.flush();}on StateError catch(error){check(error.toString().contains('not confirmed'),'unexpected partial failure');failed=true;}
      check(failed,'partial admission succeeded');
      check((await client.diagnostics()).queuedEvents==1,'wrong persisted queue count');
    }else if(phase=='second'){
      final original=jsonDecode(await fixture.readAsString()) as List;
      check(await client.ensureSession()==original[0]['session_id'],'session not restored');
      check(await client.flush()==1,'wrong confirmed count');
      check((await client.diagnostics()).queuedEvents==0,'unresolved queue remains');
    }else{throw StateError('invalid phase');}
    check(transport.admissions==1&&transport.lookups==1,'unexpected admission/lookup count');
  }finally{transport.http.close(force:true);}
}
