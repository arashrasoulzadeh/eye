"""Exercise the complete publishable-key contract against a disposable local API."""
import json
import os
import time
import urllib.request
import urllib.error
import uuid
url = os.environ["EYE_SDK_E2E_URL"]
assert url in ("http://127.0.0.1:18080", "http://127.0.0.1:18081"), "disposable local API required"
admin = os.environ["EYE_SDK_E2E_ADMIN"]
foreign = os.environ["EYE_SDK_E2E_FOREIGN_KEY"]
key = "client-boundary-" + uuid.uuid4().hex
def call(method,path,body=None,token=key,is_admin=False,player=None,want=200):
    headers={'x-admin-key' if is_admin else 'x-api-key':token,'content-type':'application/json'}
    if player:headers['Authorization']='Bearer '+player
    request=urllib.request.Request(url+path,method=method,headers=headers,data=None if body is None else json.dumps(body).encode())
    try:
        with urllib.request.urlopen(request,timeout=10) as r:status=r.status; data=r.read()
    except urllib.error.HTTPError as e:status=e.code;data=e.read()
    assert status==want,(method,path,status,want)
    return json.loads(data) if status==200 and data else None
t = call('POST', '/tenants', {'Name': 'client-boundary-' + uuid.uuid4().hex, 'APIKey': key}, admin, True)['ID']
call('PUT','/tenants/'+t+'/tier',{'tier':'enterprise'},admin,True)
s=call('POST','/sessions',{'tenant_id':t});cap=s['ID'];canonical=s['SessionID'];assert cap.startswith('es1_') and cap!=canonical
scope='?tenant_id='+t
player=call('POST','/players/resolve'+scope,{'session_id':cap})['player_key']
call('POST','/players/resolve'+scope,{'session_id':canonical},want=403)
for i,route in enumerate(['/ingest','/ingest/stream']):
    event={'session_id':cap,'event_id':'fixture'+str(i),'event_name':'win','client_ts':int(time.time()*1000),'dims':{'points':3},'payload':{}}
    assert call('POST',route,{'events':[event]})['accepted']==1
    call('POST',route,{'events':[dict(event,session_id=canonical)]},want=401)
    call('POST',route,{'events':[event]},token=foreign,want=401)
    assert call('POST','/ingest/receipts',{'events':[{'session_id':cap,'event_id':event['event_id']}]})['admitted_event_ids']==[event['event_id']]
    call('POST','/ingest/receipts',{'events':[{'session_id':canonical,'event_id':event['event_id']}]},want=401)
for pub in [True,False]:
    slug='public' if pub else 'private'
    call('POST','/admin/leaderboards'+scope,{'Slug':slug,'Name':slug,'Timezone':'UTC','Period':'all','Active':True,'Public':pub,'Algorithm':'SUM','Rules':[{'Event':'win','Fixed':1}]},admin,True)
assert [b['Slug'] for b in call('GET','/leaderboards'+scope)]==['public']
for slug,want in [('public',200),('private',404)]:
    call('GET','/leaderboards/'+slug+'/standings'+scope,player=player,want=want)
    call('GET','/leaderboards/'+slug+'/periods'+scope,player=player,want=want)
for path in ['/sessions'+scope,'/query'+scope,'/events'+scope,'/tenants','/admin/leaderboards'+scope]:call('GET',path,want=401)
print('All eight client-facing endpoints, canonical-ID rejection, cross-tenant rejection, private leaderboard denial and admin isolation passed.')
