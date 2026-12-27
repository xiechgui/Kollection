"""Index pictures individually. Never copy originals into the library."""
import struct


def inspect_image(path):
    with path.open("rb") as source:
        head = source.read(32)
        if head.startswith(b"\x89PNG\r\n\x1a\n") and head[12:16] == b"IHDR" and len(head)>=26:
            w,h,bits,color = struct.unpack(">IIBB",head[16:26])
            if not w or not h:
                raise ValueError()
            meta = dict(width=w,height=h,format="PNG",depth=bits,frames=1,
                        color={0:"Gray",2:"RGB",3:"Indexed",4:"Gray+A",6:"RGBA"}.get(color),
                        transparency=color in (4,6))
            while source.tell()<path.stat().st_size:
                if source.tell()==32:
                    source.seek(33)
                chunk = source.read(8)
                if len(chunk)<8 or chunk[4:] in (b"IDAT",b"IEND"):
                    break
                size = int.from_bytes(chunk[:4],"big")
                if chunk[4:]==b"tRNS":
                    meta["transparency"]=True
                if chunk[4:]==b"acTL" and size==8:
                    meta["frames"]=int.from_bytes(source.read(4),"big")
                    size-=4
                source.seek(size+4,1)
            return meta, path.read_bytes() if path.stat().st_size<=16*1024*1024 else None
    v,_,_ = probe(path)
    color = v.get("pix_fmt","")
    meta = dict(width=int(v["width"]),height=int(v["height"]),
                format=path.suffix[1:].upper(),color=color or None,
                depth=int(v.get("bits_per_raw_sample") or 8),
                frames=int(v["nb_frames"]) if v.get("nb_frames","").isdigit() else (None if path.suffix.lower()==".gif" else 1),
                transparency=("rgba" in color or "yuva" in color or "bgra" in color))
    if path.suffix.lower() in (".jpg",".jpeg",".gif") and path.stat().st_size<=16*1024*1024:
        return meta,path.read_bytes()
    try:
        return meta,frame(path)
    except (OSError,subprocess.SubprocessError):
        return meta,None


run_import({".jpg",".jpeg",".png",".webp",".gif",".bmp"}, inspect_image)
