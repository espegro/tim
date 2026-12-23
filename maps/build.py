"""Build the offline land scanlines and city index from Natural Earth 1:10m."""
from collections import Counter
from pathlib import Path
import gzip, json, math, struct, sys

source = Path(sys.argv[1])
dest = Path(__file__).parent
rows = [[] for _ in range(7200)]
with (source / 'ne_10m_admin_0_countries.shp').open('rb') as f:
    f.seek(100)
    while header := f.read(8):
        data = f.read(struct.unpack('>ii', header)[1]*2)
        parts, count = struct.unpack_from('<ii', data, 36)
        starts = list(struct.unpack_from(f'<{parts}i', data, 44)) + [count]
        points = [((x+180)*40, (90-y)*40) for x,y in
                  struct.iter_unpack('<dd', data[44+4*parts:])]
        for start,end in zip(starts,starts[1:]):
            for (x,y),(u,v) in zip(points[start:end-1],points[start+1:end]):
                if y > v:
                    x,y,u,v = u,v,x,y
                for row in range(math.ceil(y-.5),math.ceil(v-.5)):
                    rows[row].append(round(x+(row+.5-y)*(u-x)/(v-y)))
# Store alternating land start and end columns. Shared boundaries cancel.
with (dest/'land.gz').open('wb') as out:
    with gzip.GzipFile(fileobj=out,mode='wb',mtime=0) as f:
        for row in rows:
            edges = sorted(x for x,n in Counter(row).items() if n%2)
            assert len(edges)%2==0
            f.write(struct.pack(f'<{len(edges)+1}H',len(edges),*edges))
places = []
for feature in json.loads((source/'ne_10m_populated_places_simple.json').read_text())['features']:
    p = feature['properties']
    name = p['name']
    try:
        name = name.encode('latin1').decode('utf8')
    except UnicodeError:
        pass
    if len(name)<=16 and all(32<=ord(c)<768 for c in name):
        places.append((p['pop_max'],[name,p['latitude'],p['longitude']]))
places.sort(key=lambda p:-p[0])
(dest/'cities.json').write_text(json.dumps([dict(name=n,lat=y,lon=x) for _,(n,y,x) in places],ensure_ascii=False,separators=(',',':')))
