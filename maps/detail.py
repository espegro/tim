"""Convert the Geofabrik Eastern Norway GeoPackage into offline map samples."""
import gzip
import json
import sqlite3
import sys
from pathlib import Path

import cairo
import shapely

db = sqlite3.connect(f'file:{sys.argv[1]}?mode=ro', uri=True)
out = Path(__file__).parent
labels = []

def geometry(blob):
    # Skip the GeoPackage header and its optional envelope.
    offset = 8 + (0, 32, 48, 48, 64)[(blob[3] >> 1) & 7]
    return shapely.from_wkb(blob[offset:])

def path(ctx, shape):
    if hasattr(shape, 'geoms'):
        for part in shape.geoms:
            path(ctx, part)
    elif shape.geom_type == 'Polygon':
        path(ctx, shape.exterior)
        for ring in shape.interiors:
            path(ctx, ring)
    else:
        ctx.new_sub_path()
        for x,y in shape.coords:
            ctx.line_to(x,y)

import struct
from shapely.affinity import affine_transform

size = 2048
layers = []
for width in [.06,.3,1.6]:
    west,north = 10.85-width/2,60.11+width/4
    surface = cairo.ImageSurface(cairo.FORMAT_A8,size,size)
    ctx = cairo.Context(surface)
    ctx.set_operator(cairo.OPERATOR_SOURCE)
    ctx.set_fill_rule(cairo.FILL_RULE_EVEN_ODD)
    ctx.set_antialias(cairo.ANTIALIAS_NONE)
    layers.append((dict(north=north,west=west,width=width,places=[]),ctx))

def draw(table,classes,limit=3):
    print(table,flush=True)
    width=layers[limit-1][0]['width']
    for blob,kind,name in db.execute(f'select geom,fclass,name from gis_osm_{table}_free'):
        val=classes.get(kind,classes.get('*'))
        if val is None:
            continue
        x,u,y,v=struct.unpack_from('<dddd',blob,8)
        if x>10.85+width/2 or u<10.85-width/2 or y>60.11+width/4 or v<60.11-width/4:
            continue
        g=geometry(blob)
        for layer,ctx in layers[:limit]:
            w=layer['width']
            left,top=layer['west'],layer['north']
            if x>left+w or u<left or y>top or v<top-w/2:
                continue
            if val==7 and w>0.3 or val==6 and w>0.06:
                continue
            if val<5 and (u-x)*(v-y)<w*w/(size*size*4):
                continue
            scale=size/w
            clipped=shapely.clip_by_rect(g,left,top-w/2,left+w,top)
            if clipped.is_empty:
                continue
            shape=affine_transform(clipped,[scale,0,0,-2*scale,-left*scale,2*top*scale])
            path(ctx,shape.simplify(.45,preserve_topology=False))
            ctx.set_source_rgba(1,1,1,val/255)
            if val>=5:
                ctx.set_line_width(2 if val>=8 else 1)
                ctx.stroke()
            else:
                ctx.fill()

draw('landuse_a',dict(forest=1,residential=2,industrial=2,commercial=2))
draw('water_a',{'*':3})
draw('buildings_a',{'*':4},1)
draw('waterways',dict(river=5,canal=5))
draw('roads',dict(motorway=9,trunk=9,primary=9,secondary=8,tertiary=7,
     residential=6,unclassified=6,living_street=6))
for table,order in [('places',['city','town','village','suburb','hamlet','neighbourhood','locality']),('natural',['peak'])]:
    for blob,kind,name in db.execute(f'select geom,fclass,name from gis_osm_{table}_free'):
        if kind not in order or not name or len(name)>18 or not all(32<=ord(c)<768 for c in name):
            continue
        lon,lat=struct.unpack_from('<dd',blob,13)
        for layer,_ in layers:
            if layer['west']<lon<layer['west']+layer['width'] and layer['north']-layer['width']/2<lat<layer['north']:
                rank=order.index(kind) if table=='places' else 7
                layer['places'].append(dict(lat=lat,lon=lon,name=name,rank=rank))
for layer,_ in layers:
    layer['places'].sort(key=lambda p:p['rank'])
    print(layer['width'],len(layer['places']))
with (out/'detail.gz').open('wb') as f:
    with gzip.GzipFile(fileobj=f,mode='wb',mtime=0) as z:
        z.write(json.dumps([layer for layer,_ in layers],separators=(',',':')).encode()+b'\n')
        for _,ctx in layers:
            z.write(ctx.get_target().get_data())
