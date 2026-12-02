import type { Room } from "livekit-client";

declare global {
  interface Window {
    LivekitClient: typeof import("livekit-client");
    publisher: { peer: RTCPeerConnection; timer: number; audio: AudioContext; tone: OscillatorNode; canvas: HTMLCanvasElement };
    viewerRoom: Room;
    viewerAudio?: { context: AudioContext; source: MediaStreamAudioSourceNode; analyser: AnalyserNode };
  }

  interface HTMLVideoElement {
    readonly webkitAudioDecodedByteCount: number;
  }
}

// These functions run inside separate Chromium pages. The publisher never opens a device.
export async function publish({ whipUrl, whipToken }: { whipUrl: string; whipToken: string }) {
  const canvas = document.createElement("canvas");
  canvas.width = 320;
  canvas.height = 240;
  document.body.append(canvas);
  const graphics = canvas.getContext("2d");
  if (!graphics) throw new Error("Chromium needs a 2D canvas");
  let frame = 0;
  const paint = () => {
    graphics.fillStyle = frame++ % 20 < 10 ? "#ff5040" : "#4090ff";
    graphics.fillRect(0, 0, canvas.width, canvas.height);
    graphics.fillStyle = "white";
    graphics.fillText(String(frame), 10, 20);
  };
  paint();
  const timer = window.setInterval(paint, 65);
  const audio = new AudioContext();
  const output = audio.createMediaStreamDestination();
  const tone = audio.createOscillator();
  tone.connect(output);
  tone.start();
  await audio.resume();
  const peer = new RTCPeerConnection();
  window.publisher = { peer, timer, audio, tone, canvas };
  peer.addTransceiver(output.stream.getAudioTracks()[0], { direction: "sendonly" });
  const video = peer.addTransceiver(canvas.captureStream(15).getVideoTracks()[0], { direction: "sendonly" });
  const codecs = (RTCRtpSender.getCapabilities("video")?.codecs ?? []).filter(c => c.mimeType.toLowerCase() === "video/h264");
  if (!codecs.length) throw new Error("Chromium needs an H.264 encoder");
  video.setCodecPreferences(codecs);
  await peer.setLocalDescription(await peer.createOffer());
  const deadline = Date.now() + 10000;
  while (peer.iceGatheringState !== "complete" && Date.now() < deadline) {
    await new Promise(resolve => setTimeout(resolve, 100));
  }
  const response = await fetch(whipUrl, {
    method: "POST",
    headers: { "Content-Type": "application/sdp", Authorization: "Bearer " + whipToken },
    body: peer.localDescription!.sdp,
  });
  if (response.status !== 201) throw new Error("WHIP returned HTTP " + response.status);
  await peer.setRemoteDescription({ type: "answer", sdp: await response.text() });
}

export async function subscribe({ websocketUrl, token }: { websocketUrl: string; token: string }) {
  const room = new window.LivekitClient.Room();
  window.viewerRoom = room;
  room.on(window.LivekitClient.RoomEvent.TrackSubscribed, track => {
    const element = track.attach();
    element.autoplay = true;
    document.body.append(element);
    void element.play();
    if (track.kind === "audio") {
      const context = new AudioContext();
      const source = context.createMediaStreamSource(new MediaStream([track.mediaStreamTrack]));
      const analyser = context.createAnalyser();
      source.connect(analyser);
      window.viewerAudio = { context, source, analyser };
      void context.resume();
    }
  });
  await room.connect(websocketUrl, token);
}

export function receivedMedia() {
  const frames = document.querySelector("video")?.getVideoPlaybackQuality().totalVideoFrames ?? 0;
  const analyser = window.viewerAudio?.analyser;
  if (!analyser || frames < 15) return false;
  const samples = new Float32Array(analyser.fftSize);
  analyser.getFloatTimeDomainData(samples);
  return samples.some(sample => Math.abs(sample) > 0.01) && frames;
}
