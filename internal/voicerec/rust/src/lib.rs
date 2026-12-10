//! The native implementation of package voicerec: captures the default
//! microphone with cpal and writes an interleaved 16-bit WAV with hound.
//! The Go side converts the result to mono 16 kHz before using it as a sample.

mod mygo;

use cpal::traits::{DeviceTrait, HostTrait, StreamTrait};
use cpal::{Sample, Stream};
use hound::{SampleFormat, WavSpec, WavWriter};
use mygo::*;
use std::fs::File;
use std::io::BufWriter;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex};

type Writer = Arc<Mutex<Option<WavWriter<BufWriter<File>>>>>;

pub fn make_recorder() -> Result<Arc<dyn Recorder>, Error> {
    Ok(Arc::new(MicRecorder {
        session: Mutex::new(None),
        level: Arc::new(AtomicU64::new(0)),
    }))
}

struct Session {
    // Dropping the stream stops the capture callback.
    stream: Stream,
    writer: Writer,
}

struct MicRecorder {
    session: Mutex<Option<Session>>,
    level: Arc<AtomicU64>,
}

impl Recorder for MicRecorder {
    fn start(&self, path: String) -> Result<(), Error> {
        let mut session = self
            .session
            .lock()
            .map_err(|_| Error::other("录音状态已损坏"))?;
        if session.is_some() {
            return Err(Error::other("录音已经在进行中"));
        }
        let host = cpal::default_host();
        let device = host
            .default_input_device()
            .ok_or_else(|| Error::other("未找到可用的麦克风"))?;
        let config = device
            .default_input_config()
            .map_err(|e| Error::other(format!("读取麦克风配置失败：{e}")))?;
        let spec = WavSpec {
            channels: config.channels(),
            sample_rate: config.sample_rate(),
            bits_per_sample: 16,
            sample_format: SampleFormat::Int,
        };
        let writer = WavWriter::create(&path, spec)
            .map_err(|e| Error::other(format!("创建录音文件失败：{e}")))?;
        let writer: Writer = Arc::new(Mutex::new(Some(writer)));
        let level = Arc::clone(&self.level);
        level.store(0f64.to_bits(), Ordering::Relaxed);

        let on_error = |e| eprintln!("录音采样错误：{e}");
        let stream = match config.sample_format() {
            cpal::SampleFormat::I16 => {
                let w = Arc::clone(&writer);
                let l = Arc::clone(&level);
                device.build_input_stream(
                    config.into(),
                    move |data: &[i16], _| write_samples(&w, data.iter().map(|s| i16::from_sample(*s)), &l),
                    on_error,
                    None,
                )
            }
            cpal::SampleFormat::I32 => {
                let w = Arc::clone(&writer);
                let l = Arc::clone(&level);
                device.build_input_stream(
                    config.into(),
                    move |data: &[i32], _| write_samples(&w, data.iter().map(|s| i16::from_sample(*s)), &l),
                    on_error,
                    None,
                )
            }
            cpal::SampleFormat::U8 => {
                let w = Arc::clone(&writer);
                let l = Arc::clone(&level);
                device.build_input_stream(
                    config.into(),
                    move |data: &[u8], _| write_samples(&w, data.iter().map(|s| i16::from_sample(*s)), &l),
                    on_error,
                    None,
                )
            }
            cpal::SampleFormat::F32 => {
                let w = Arc::clone(&writer);
                let l = Arc::clone(&level);
                device.build_input_stream(
                    config.into(),
                    move |data: &[f32], _| write_samples(&w, data.iter().map(|s| i16::from_sample(*s)), &l),
                    on_error,
                    None,
                )
            }
            cpal::SampleFormat::I64 | cpal::SampleFormat::U64 | cpal::SampleFormat::F64 => {
                return Err(Error::other("麦克风使用了不支持的采样格式"));
            }
            _ => return Err(Error::other("麦克风使用了不支持的采样格式")),
        }
        .map_err(|e| Error::other(format!("启动麦克风失败：{e}")))?;
        stream
            .play()
            .map_err(|e| Error::other(format!("开始录音失败：{e}")))?;
        *session = Some(Session { stream, writer });
        Ok(())
    }

    fn stop(&self) -> Result<(), Error> {
        let session = self
            .session
            .lock()
            .map_err(|_| Error::other("录音状态已损坏"))?
            .take()
            .ok_or_else(|| Error::other("没有正在进行的录音"))?;
        // The callback is done once the stream is dropped.
        drop(session.stream);
        let mut writer = session
            .writer
            .lock()
            .map_err(|_| Error::other("录音数据已损坏"))?;
        if let Some(mut w) = writer.take() {
            w.flush()
                .map_err(|e| Error::other(format!("保存录音文件失败：{e}")))?;
        }
        drop(writer);
        self.level.store(0f64.to_bits(), Ordering::Relaxed);
        Ok(())
    }

    fn level(&self) -> f64 {
        f64::from_bits(self.level.load(Ordering::Relaxed))
    }

    fn recording(&self) -> bool {
        self.session
            .lock()
            .map(|s| s.is_some())
            .unwrap_or(false)
    }
}

fn write_samples<I: Iterator<Item = i16>>(writer: &Writer, samples: I, level: &AtomicU64) {
    let mut peak = 0.0f64;
    let mut guard = match writer.lock() {
        Ok(g) => g,
        Err(_) => return,
    };
    if let Some(w) = guard.as_mut() {
        for sample in samples {
            let value = sample as f64 / 32768.0;
            if value.abs() > peak {
                peak = value.abs();
            }
            let _ = w.write_sample(sample);
        }
    }
    let last = f64::from_bits(level.load(Ordering::Relaxed));
    level.store(peak.max(last * 0.86).min(1.0).to_bits(), Ordering::Relaxed);
}
