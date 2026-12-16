"""Render Ader utterances to a single WAV using the Piper Python API."""

import json
import sys
import wave


def load_voice(model):
    try:
        from piper_tts import PiperVoice, SynthesisConfig
    except ModuleNotFoundError as error:
        if error.name != "piper_tts":
            raise
        try:
            from piper import PiperVoice, SynthesisConfig
        except ModuleNotFoundError as legacy_error:
            if legacy_error.name != "piper":
                raise
            raise RuntimeError("install the piper-tts package in the selected Python") from None

    return PiperVoice.load(model), SynthesisConfig


def synthesize(voice, config_type, output, utterances, trailing_pause):
    pending_pause = 0
    has_samples = False
    frames = 0
    timings = []
    with wave.open(output, "wb") as wav:
        wav.setframerate(voice.config.sample_rate)
        wav.setsampwidth(2)
        wav.setnchannels(1)
        for index, utterance in enumerate(utterances):
            start = None
            rate = utterance["rate_percent"]
            config = config_type(length_scale=voice.config.length_scale * 100 / rate)
            for chunk in voice.synthesize(utterance["text"], syn_config=config):
                audio = chunk.audio_int16_bytes
                if not audio:
                    continue
                if pending_pause:
                    silence_samples = round(wav.getframerate() * pending_pause / 1000)
                    wav.writeframesraw(bytes(silence_samples * wav.getsampwidth()))
                    frames += silence_samples
                    pending_pause = 0
                if start is None:
                    start = frames
                wav.writeframesraw(audio)
                frames += len(audio) // wav.getsampwidth()
                has_samples = True
            if start is not None:
                rate = wav.getframerate()
                timings.append({"Index": index, "Start": start * 1000000 // rate, "End": frames * 1000000 // rate})
            pending_pause = utterance["pause_after_ms"] if has_samples else 0
        if trailing_pause and has_samples and pending_pause:
            silence_samples = round(wav.getframerate() * pending_pause / 1000)
            wav.writeframesraw(bytes(silence_samples * wav.getsampwidth()))
    return timings


if __name__ == "__main__":
    try:
        voice, config_type = load_voice(sys.argv[1])
        if sys.argv[2] == "--stream":
            for line in sys.stdin.buffer:
                request = json.loads(line)
                timings = synthesize(voice, config_type, request["path"], request["utterances"], True)
                print(json.dumps(timings), flush=True)
        else:
            timings = synthesize(voice, config_type, sys.argv[2], json.load(sys.stdin.buffer), False)
            if not timings:
                raise RuntimeError("the voice produced no audio")
    except Exception as error:
        sys.exit(str(error))
