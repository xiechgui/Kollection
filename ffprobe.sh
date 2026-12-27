#!/bin/bash
set -euo pipefail
cd ffmpeg
git archive --prefix=ffmpeg-8.0.4/ HEAD | gzip -1 > ../ffmpeg-source.tar.gz
./configure --arch=x86_64 --target-os=mingw32 --cross-prefix=x86_64-w64-mingw32- \
 --disable-autodetect --disable-everything --disable-network --disable-doc --disable-debug \
 --disable-x86asm --enable-ffmpeg --disable-ffplay --enable-ffprobe --disable-avdevice \
 --enable-avfilter --enable-swscale --enable-swresample --enable-protocol=file,pipe --enable-filter=scale,format --enable-muxer=image2pipe --enable-encoder=mjpeg \
 --enable-demuxer=image2,mov,matroska,avi,asf,mpegts,mpegps,flv,h264,hevc \
 --enable-parser=mjpeg,webp,h264,hevc,av1,mpeg4video,mpegvideo,vp9,aac \
 --enable-decoder=mjpeg,webp,bmp,gif,h264,hevc,mpeg4,mpeg2video,vp9,av1 --extra-ldflags=-static
make -j"$(nproc)" ffprobe.exe ffmpeg.exe
mkdir -p ../bundle
cp ffmpeg.exe ffprobe.exe COPYING.LGPLv2.1 ../bundle/
cp ../ffprobe.sh ../bundle/
ffmpeg -loglevel error -f lavfi -i color=size=320x180:rate=25 -t 2 -c:v libx264 -pix_fmt yuv420p ../bundle/sample.mp4
