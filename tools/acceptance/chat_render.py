"""Add chapter captions to genuine Chromium frames. Requires Pillow, ffmpeg and CJK fonts."""
import argparse
import json
from pathlib import Path
import shutil
import subprocess
import tempfile

from PIL import Image, ImageDraw, ImageFont


W,H=1280,720
TOP,WINDOW=44,604
BG="#10202b"
ACCENT="#a9d9c8"
TEXT="#f2f5ef"
MUTED="#adc2c4"


def fonts(root,size,bold=False):
    return ImageFont.truetype(str(root/f"NotoSansCJK-{'Bold' if bold else 'Regular'}.ttc"), size, index=2)


def frame_overlay(path, scene, curr, count, fontroot):
    img=Image.new('RGBA',(W,H),(0,0,0,0))
    d=ImageDraw.Draw(img)
    d.rectangle((0,0,W,TOP-1),fill=BG)
    d.rectangle((0,TOP-2,W,TOP-1),fill="#43606a")
    d.rectangle((0,TOP+WINDOW,W,H),fill=BG)
    d.rectangle((0,TOP+WINDOW,W,TOP+WINDOW+1),fill="#43606a")
    d.rounded_rectangle((19,12,23,31),radius=2,fill=ACCENT)
    def txt(x,y,value,size=17,bold=False,color=TEXT,anchor="lm"):
        d.text((x,y),value,font=fonts(fontroot,size,bold),fill=color,anchor=anchor,stroke_width=0)
    txt(34,21,"磁星维基",20,True)
    txt(137,22,"/   CHATROOMS",14,False,MUTED)
    if len(scene["views"])==2:
        txt(386,21,"A   管理员  ·  wikiadmin",17,True)
        txt(700,21,"B   普通成员  ·  wikireader",17,True)
    else:
        txt(312,21,"管理员视角" if scene['views']==['admin'] else "普通成员视角",16,False,MUTED)
    d.ellipse((1112,17,1119,24),fill=ACCENT)
    txt(1254,21,"本地原型实录",16,False,ACCENT,"rm")
    txt(26,672,scene['title'],24,True)
    txt(27,702,scene['detail'],16,False,MUTED)
    txt(1253,674,f"{curr:02d}   /   {count:02d}",17,True,ACCENT,"rm")
    # All graphics stay outside the actual recorded browser viewport.
    img.save(path)


def stream_manifest(sources, duration, manifest):
    lines=["ffconcat version 1.0"]
    for i,(t,p) in enumerate(sources):
        end=sources[i+1][0] if i+1<len(sources) else duration
        name=Path(p).resolve().as_posix().replace("'","'\\''")
        lines+=["file '"+name+"'",f"duration {max(0.0001,end-t):.6f}"]
    lines.append("file '"+Path(sources[-1][1]).resolve().as_posix().replace("'","'\\''")+"'")
    manifest.write_text("\n".join(lines)+"\n")


def render(takes, output, fontroot):
    scenes=json.loads((takes/'takes.json').read_text())
    if not scenes: raise ValueError("no Chromium takes")
    output.parent.mkdir(parents=True,exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="chat-screen-edit-") as tmp:
        stage=Path(tmp)
        allclips=[]
        for ix,scene in enumerate(scenes,start=1):
            base=takes/scene['slug']
            color="0x10202b"
            dur=scene["duration"]
            args=["ffmpeg","-nostdin","-loglevel","error","-filter_complex_threads","2","-y"]
            views=scene['views']
            siz=(634,WINDOW) if len(views)==2 else (W,WINDOW)
            inputs=[]
            for n,v in enumerate(views):
                manifest=stage/f"{ix}-{n}.ffconcat"
                stream_manifest([(t,base/name) for t,name in scene['frames'][v]],dur,manifest)
                args+=["-f","concat","-safe","0","-i",str(manifest)]
                inputs.append(f"[{n}:v]fps=25,scale={siz[0]}:{siz[1]}:force_original_aspect_ratio=decrease:force_divisible_by=2,"+
                    f"pad={siz[0]}:{siz[1]}:(ow-iw)/2:(oh-ih)/2:color={color},setsar=1,format=yuv420p[v{n}]")
            overlay=stage/f"{ix}.png"
            frame_overlay(overlay,scene,ix,len(scenes),fontroot)
            args+=["-loop","1","-framerate","25","-i",str(overlay)]
            if len(views)==2:
                inputs+=["[v0]pad=646:604:0:0:color=0x10202b[a]","[a][v1]hstack=inputs=2[v]"]
                prev="v"
            else: prev="v0"
            inputs+= [f"[{prev}]pad={W}:{H}:0:{TOP}:color={color}[canvas]",
                      f"[canvas][{len(views)}:v]overlay=0:0:format=auto,format=yuv420p[out]"]
            clip=stage/f"clip{ix:02d}.mp4"
            args+=["-filter_complex",";".join(inputs),"-map","[out]","-an","-t",str(dur),
                "-c:v","libx264","-threads","2","-preset","veryfast","-crf","19","-profile:v","high",
                "-level","3.1","-pix_fmt","yuv420p","-color_range","tv","-colorspace","bt709",
                "-color_trc","bt709","-color_primaries","bt709","-g","50",str(clip)]
            subprocess.run(args,check=True)
            allclips.append(clip)
        concat=stage/"chapters.txt"
        concat.write_text("".join(f"file '{p.as_posix()}'\n" for p in allclips))
        subprocess.run(["ffmpeg","-nostdin","-loglevel","error","-y","-f","concat","-safe","0","-i",str(concat),
            "-map","0:v:0","-c","copy","-an","-movflags","+faststart","-metadata",
            "title=磁星聊天室 | 本地原型实录",str(output)],check=True)

if __name__=="__main__":
    q=argparse.ArgumentParser(description=__doc__)
    q.add_argument("takes",type=Path)
    q.add_argument("output",type=Path)
    q.add_argument("--fonts",type=Path,default=Path("/usr/share/fonts/opentype/noto"))
    p=q.parse_args()
    render(p.takes,p.output,p.fonts)
