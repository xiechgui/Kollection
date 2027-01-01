"""One video per item, regardless of title or directory structure."""
from fractions import Fraction


def inspect_video(path):
    v,streams,fmt = probe(path)
    audio = [s for s in streams if s.get("codec_type")=="audio"]
    languages = {s.get("tags",{}).get("language") for s in streams if s.get("codec_type")=="subtitle"}
    duration = float(fmt.get("duration") or v.get("duration") or 0)
    fps = v.get("avg_frame_rate") or v.get("r_frame_rate")
    transfer = v.get("color_transfer")
    bits = v.get("bits_per_raw_sample")
    pix = v.get("pix_fmt","")
    depth = int(bits) if bits and bits.isdigit() else next((n for n in [10,12,16] if str(n) in pix),8 if pix else None)
    meta = dict(width=v["width"],height=v["height"],duration=duration or None,
                codec=v.get("codec_name"),format=fmt.get("format_name"),depth=depth,
                fps=float(Fraction(fps)) if fps and not fps.endswith("/0") else None,
                bitrate=int(fmt.get("bit_rate") or 0) or None,tracks=len(audio),
                audio=sorted({s["codec_name"] for s in audio if s.get("codec_name")}),
                languages=sorted(x for x in languages if x),
                hdr={"smpte2084":"PQ","arib-std-b67":"HLG","bt709":"SDR"}.get(transfer))
    try:
        return meta,frame(path,min(60,duration*0.15))
    except (OSError,subprocess.SubprocessError):
        return meta,None


run_import({".mp4",".m4v",".mov",".mkv",".webm",".avi",".wmv",".flv",".ts",".m2ts",".mpg",".mpeg"}, inspect_video)
