FROM alpine:3.24 AS ffmpegbuild

ARG FFMPEG_VERSION=9.1

RUN apk add --no-cache \
    build-base \
    curl \
    linux-headers \
    nasm \
    openssl-dev \
    openssl-libs-static \
    pkgconf \
    xz \
    zlib-dev \
    zlib-static

RUN curl -fsSL --retry 3 -o /tmp/ffmpeg.tar.xz \
      "https://ffmpeg.org/releases/ffmpeg-${FFMPEG_VERSION}.tar.xz" \
    && echo "1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433  /tmp/ffmpeg.tar.xz" | sha256sum -c - \
    && tar -xJf /tmp/ffmpeg.tar.xz -C /tmp \
    && rm /tmp/ffmpeg.tar.xz

WORKDIR /tmp/ffmpeg-${FFMPEG_VERSION}

RUN ./configure \
      --prefix=/opt/ffmpeg \
      --disable-everything \
      --disable-doc \
      --disable-debug \
      --disable-ffplay \
      --disable-ffprobe \
      --enable-ffmpeg \
      --enable-network \
      --enable-openssl \
      --enable-zlib \
      --enable-pthreads \
      --enable-swscale \
      --enable-swresample \
      --enable-avfilter \
      --enable-protocol=file,http,https,tcp,tls,crypto,cache,httpproxy,pipe,data \
      --enable-demuxer=hls,mpegts,mov,matroska,flv,avi,mpegvideo,mp3,aac,image2,concat \
      --enable-muxer=mp4,mov,ipod,image2,mjpeg,adts \
      --enable-decoder=h264,hevc,vp8,vp9,av1,mpeg4,mpeg2video,mpeg1video,mjpeg,png,flv,aac,mp3,ac3,eac3,opus,vorbis,alac,theora,vc1,wmv3,wmv2 \
      --enable-encoder=mjpeg \
      --enable-parser=h264,hevc,vp8,vp9,av1,mpeg4video,mpegvideo,mjpeg,aac,mpegaudio,ac3 \
      --enable-bsf=aac_adtstoasc,extract_extradata,h264_mp4toannexb,hevc_mp4toannexb,hevc_metadata,h264_metadata,vp9_superframe \
      --enable-filter=scale,format,crop,aresample,null,setpts,trim \
      --pkg-config-flags="--static" \
      --extra-cflags="-Os -ffunction-sections -fdata-sections" \
      --extra-ldflags="-static -Wl,--gc-sections -s" \
    && make -j"$(nproc)" ffmpeg \
    && strip ffmpeg \
    && mkdir -p /opt/kfarm-tools \
    && install -m 0755 ffmpeg /opt/kfarm-tools/ffmpeg

FROM golang:1.27.4-alpine3.24 AS gobuild
WORKDIR /app

ARG GO_TAGS=""

COPY coordinator/go.mod coordinator/go.sum ./
RUN go mod download

COPY coordinator/ .
RUN CGO_ENABLED=0 go build -v -tags="${GO_TAGS}" -o /usr/local/bin/app ./cmd/coordinator

FROM alpine:3.24
WORKDIR /app

RUN apk add --no-cache \
    ansible \
    bash \
    ca-certificates \
    openssh \
    py3-pip \
    python3 \
    sshpass \
    && mkdir -p /root/.ssh /keys /opt/kfarm-tools \
    && ssh-keygen -t ed25519 -f /root/.ssh/id_ed25519 -N "" -q

COPY --from=gobuild /usr/local/bin/app .
COPY --from=ffmpegbuild /opt/kfarm-tools/ffmpeg /opt/kfarm-tools/ffmpeg

ENTRYPOINT ["./app"]
