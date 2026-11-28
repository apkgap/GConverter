// Dynamic per-OutputType settings inspector — exact control matrix of docs/03 § 4.4 (XAML-verified
// ranges / tick lists / recommended bands / defaults) plus the ConversionSettingsRelevant gating:
// a control renders ONLY when its key is seeded for the preset's OutputType (docs/00 § 2.6), and
// the Advanced-mode (EnableFFMPEGCustomCommand) toggle swaps the whole normal grid for the custom
// FFmpeg arguments textarea exactly like CustomSettingsDataTemplate does.
//
// The legacy Avif ComboBox BUG is FIXED here (docs/00 § 16 / docs/03 § 4.3): Avif is selectable and
// gets a real image control set (legacy shipped no data template; the data model seeds
// ImageQuality/ImageScale/ImageRotation/ImageClampSizePowerOf2/ImageMaximumSize — we render those).
// Ico and Pdf keep the legacy EmptyDataTemplate behaviour (nothing seeded → nothing editable).

import { useEffect, useState } from 'react';
import type { PresetDTO, VideoEncodingSpeed } from '../types/domain';
import {
  SettingAudioBitrate,
  SettingAudioChannelCount,
  SettingAudioEncodingMode,
  SettingEnableAudio,
  SettingEnableFFMPEGCustomCommand,
  SettingFFMPEGCustomCommand,
  SettingImageClampSizePowerOf2,
  SettingImageMaximumSize,
  SettingImageQuality,
  SettingImageRotation,
  SettingImageScale,
  SettingVideoEncodingSpeed,
  SettingVideoFramesPerSecond,
  SettingVideoQuality,
  SettingVideoRotation,
  SettingVideoScale,
} from '../types/domain';
import {
  AUDIO_CHANNEL_COUNTS,
  MP3_MODES,
  ROTATION_VALUES,
  VIDEO_ENCODING_SPEEDS,
  WAV_BIT_DEPTH_MODES,
} from '../lib/domainMath';
import { enumDisplayName, t } from '../i18n/translate';
import type { I18nKey } from '../i18n/catalog';
import { runtimeSurface } from '../lib/wails';
import { formatBitrate, formatPercent, TickSlider } from './TickSlider';

const VIDEO_SCALE_TICKS = [0.075, 0.125, 0.25, 0.5, 0.75, 1, 1.25, 1.5, 1.75, 2];
const IMAGE_SCALE_TICKS = [0.075, 0.125, 0.25, 0.5, 0.75, 1, 1.25, 1.5, 1.75, 2, 3, 4, 6, 8, 12, 16];
const MP3_VBR_TICKS = [65, 85, 100, 115, 130, 165, 175, 190, 225, 245];
const MP3_CBR_TICKS = [8, 16, 24, 32, 40, 48, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320];
const OGG_TICKS = [32, 48, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 500];
const AAC_TICKS = [16, 32, 48, 64, 80, 96, 112, 128, 155, 192, 224, 256, 340, 460];

const WAV_TOOLTIP_KEYS: Record<string, I18nKey> = {
  Wav8: 'Wav8bitsDescription',
  Wav16: 'Wav16bitsDescription',
  Wav24: 'Wav24bitsDescription',
  Wav32: 'Wav32bitsDescription',
};

interface MatrixProps {
  preset: PresetDTO;
  onChange: (patch: Partial<PresetDTO>) => void;
}

export function OutputTypeMatrix({ preset, onChange }: MatrixProps): JSX.Element {
  const settings = preset.settings;
  const has = (key: string): boolean =>
    Object.prototype.hasOwnProperty.call(settings, key);
  const num = (key: string, fallback: number): number => {
    const raw = settings[key];
    const v = raw === undefined ? Number.NaN : Number.parseFloat(raw.replace(',', '.'));
    return Number.isNaN(v) ? fallback : v;
  };
  const setKey = (key: string, value: string): void => {
    // SetSettingsValue parity: irrelevant keys are silently dropped by the engine; the UI only
    // renders seeded keys, so a write here is always relevant (docs/00 § 2.5).
    if (!has(key)) {
      return;
    }
    onChange({ settings: { ...settings, [key]: value } });
  };

  const customEnabled = settings[SettingEnableFFMPEGCustomCommand] === 'True';

  const patchSettings = (partial: Record<string, string>): void => {
    onChange({ settings: { ...settings, ...partial } });
  };

  const isAudio = ['Aac', 'Flac', 'Mp3', 'Ogg', 'Wav'].includes(preset.outputType);
  const isVideo = ['Avi', 'Mkv', 'Mp4', 'Ogv', 'Webm'].includes(preset.outputType);
  const isImage = ['Avif', 'Jpg', 'Png', 'Webp'].includes(preset.outputType);
  const isGif = preset.outputType === 'Gif';

  // ---- bitrate slider descriptor per output type (§ 4.4 rows) -------------------------------
  interface BitrateDesc {
    min: number;
    max: number;
    ticks: readonly number[];
    band: readonly [number, number];
  }
  const mp3Mode = settings[SettingAudioEncodingMode] ?? 'Mp3VBR';
  const bitrateDesc = ((): BitrateDesc | null => {
    switch (preset.outputType) {
      case 'Mp3':
        return mp3Mode === 'Mp3CBR'
          ? { min: 8, max: 320, ticks: MP3_CBR_TICKS, band: [128, 256] }
          : { min: 65, max: 245, ticks: MP3_VBR_TICKS, band: [115, 245] };
      case 'Ogg':
        return { min: 32, max: 500, ticks: OGG_TICKS, band: [80, 192] };
      case 'Aac':
        return { min: 16, max: 460, ticks: AAC_TICKS, band: [96, 256] };
      case 'Avi':
        return { min: 65, max: 245, ticks: MP3_VBR_TICKS, band: [115, 245] }; // Mp3VBR audio section
      case 'Mkv':
      case 'Mp4':
        return { min: 16, max: 460, ticks: AAC_TICKS, band: [96, 256] }; // AacVBR audio section
      case 'Ogv':
      case 'Webm':
        return { min: 32, max: 500, ticks: OGG_TICKS, band: [80, 192] }; // OggVBR audio section
      default:
        return null;
    }
  })();
  const audioSectionEnabled = !isVideo || settings[SettingEnableAudio] !== 'False';

  // ---- video quality descriptor (§ 4.4) -------------------------------------------------------
  const videoQualityDesc = ((): BitrateDesc | null => {
    switch (preset.outputType) {
      case 'Avi':
        return { min: 0, max: 30, ticks: [0, 5, 10, 15, 20, 25, 30], band: [20, 28] };
      case 'Mkv':
      case 'Mp4':
        return { min: 0, max: 51, ticks: [0, 5, 10, 15, 20, 25, 30, 35, 40, 45, 51], band: [20, 33] };
      case 'Ogv':
        return { min: 0, max: 10, ticks: [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10], band: [5, 8] };
      case 'Webm':
        return { min: 0, max: 63, ticks: [0, 5, 10, 15, 20, 25, 30, 35, 40, 45, 50, 55, 60, 63], band: [20, 40] };
      default:
        return null;
    }
  })();
  const videoCodecTag: Partial<Record<string, string>> = {
    Avi: 'Xvid',
    Mkv: 'H.264',
    Mp4: 'H.264',
    Ogv: 'theora',
    Webm: 'vp9',
  };
  const audioCodecTag: Partial<Record<string, string>> = {
    Avi: 'Mp3',
    Mkv: 'AAC',
    Mp4: 'AAC',
    Ogv: 'vorbis',
    Webm: 'Ogg vorbis',
  };
  // Scale label precision per legacy XAML: {0:P0} for Gif/Avi/Webm, {0:P1} elsewhere.
  const scaleDecimals: 0 | 1 =
    preset.outputType === 'Gif' || preset.outputType === 'Avi' || preset.outputType === 'Webm' ? 0 : 1;

  const [templateWarningDismissed, setTemplateWarningDismissed] = useState(false);
  useEffect(() => {
    setTemplateWarningDismissed(false);
  }, [preset.fullName, customEnabled]);

  return (
    <div className="space-y-4">
      {/* Advanced mode gate (ConversionSettingsSelectorStyle → CustomSettingsDataTemplate) */}
      {has(SettingEnableFFMPEGCustomCommand) && (
        <label className="flex items-center gap-2 text-sm font-semibold text-fc-text">
          <input
            type="checkbox"
            checked={customEnabled}
            onChange={(e) => setKey(SettingEnableFFMPEGCustomCommand, e.target.checked ? 'True' : 'False')}
          />
          {t('AdvancedMode')}
        </label>
      )}

      {customEnabled && has(SettingFFMPEGCustomCommand) ? (
        <div className="space-y-1">
          <div className="flex items-center justify-between">
            <label className="text-sm font-semibold text-fc-text" htmlFor="fc-custom-args">
              {t('FFMPEGCustomArguments')}
            </label>
            <a
              href="https://ffmpeg.org/ffmpeg.html"
              onClick={(e) => {
                e.preventDefault();
                runtimeSurface.browserOpenURL('https://ffmpeg.org/ffmpeg.html');
              }}
              className="text-xs text-fc-main hover:underline"
            >
              {t('Help')}
            </a>
          </div>
          <textarea
            id="fc-custom-args"
            className="fc-textarea h-24 w-full rounded border border-fc-warning bg-fc-warningBg p-2 font-mono text-xs text-fc-text"
            title={t('FFMPEGCustomArgumentsTooltip')}
            value={settings[SettingFFMPEGCustomCommand] ?? ''}
            onChange={(e) => setKey(SettingFFMPEGCustomCommand, e.target.value)}
          />
          {!templateWarningDismissed && (
            <div className="flex items-start gap-2 rounded border border-fc-warning bg-fc-warningBg p-2 text-xs text-fc-warningText">
              <span>⚠</span>
              <span>{t('FFMPEGCustomArgumentsTooltip')}</span>
              <button
                type="button"
                className="ml-auto shrink-0 text-fc-secondary hover:text-fc-text"
                onClick={() => setTemplateWarningDismissed(true)}
                aria-label={t('Dismiss')}
              >
                ×
              </button>
            </div>
          )}
        </div>
      ) : (
        <>
          {/* ------------------------------------------------ Audio (standalone types) */}
          {isAudio && (
            <fieldset className="rounded border border-fc-controlBorder p-2">
              <legend className="px-1 text-xs font-bold uppercase tracking-wide text-fc-secondary">
                {t('AudioTitle')}
              </legend>
              <div className="space-y-3">
                {preset.outputType === 'Wav' && has(SettingAudioEncodingMode) && (
                  <div>
                    <div className="mb-1 text-sm">{t('Encoding')}</div>
                    <div className="flex gap-2">
                      {WAV_BIT_DEPTH_MODES.map((mode) => (
                        <label key={mode} className="flex items-center gap-1 text-sm" title={t(WAV_TOOLTIP_KEYS[mode])}>
                          <input
                            type="radio"
                            name={`wav-enc-${preset.fullName}`}
                            checked={settings[SettingAudioEncodingMode] === mode}
                            onChange={() => setKey(SettingAudioEncodingMode, mode)}
                          />
                          {mode.replace('Wav', '')}-bits
                        </label>
                      ))}
                    </div>
                  </div>
                )}
                {preset.outputType === 'Mp3' && has(SettingAudioEncodingMode) && (
                  <div>
                    <div className="mb-1 text-sm">{t('Encoding')}</div>
                    <div className="flex gap-3">
                      {MP3_MODES.map((mode) => (
                        <label
                          key={mode}
                          className="flex items-center gap-1 text-sm"
                          title={mode === 'Mp3VBR' ? t('Mp3VbrDescription') : t('Mp3CbrDescription')}
                        >
                          <input
                            type="radio"
                            name={`mp3-enc-${preset.fullName}`}
                            checked={settings[SettingAudioEncodingMode] === mode}
                            onChange={() => setKey(SettingAudioEncodingMode, mode)}
                          />
                          {mode === 'Mp3VBR' ? 'VBR' : 'CBR'}
                        </label>
                      ))}
                    </div>
                  </div>
                )}
                {bitrateDesc !== null && has(SettingAudioBitrate) && (
                  <div>
                    <div className="mb-1 text-sm">{t('Quality')}</div>
                    <TickSlider
                      value={num(SettingAudioBitrate, bitrateDesc.band[0])}
                      min={bitrateDesc.min}
                      max={bitrateDesc.max}
                      ticks={bitrateDesc.ticks}
                      band={bitrateDesc.band}
                      onChange={(v) => setKey(SettingAudioBitrate, String(Math.round(v)))}
                      format={formatBitrate}
                      ariaLabel={`${preset.outputType} ${t('Quality')}`}
                    />
                  </div>
                )}
                {has(SettingAudioChannelCount) && (
                  <div>
                    <div className="mb-1 text-sm" title={t('ChannelCountTooltip')}>
                      {t('ChannelCountTitle')}
                    </div>
                    <div className="flex gap-3">
                      {AUDIO_CHANNEL_COUNTS.map((opt) => (
                        <label key={opt.value} className="flex items-center gap-1 text-sm">
                          <input
                            type="radio"
                            name={`ch-${preset.fullName}`}
                            checked={(settings[SettingAudioChannelCount] ?? '0') === opt.value}
                            onChange={() => setKey(SettingAudioChannelCount, opt.value)}
                          />
                          {t(opt.labelKey)}
                        </label>
                      ))}
                    </div>
                  </div>
                )}
              </div>
            </fieldset>
          )}

          {/* ------------------------------------------------ Video containers */}
          {isVideo && (
            <>
              {has(SettingEnableAudio) && (
                <label className="flex items-center gap-2 text-sm font-semibold text-fc-text">
                  <input
                    type="checkbox"
                    checked={settings[SettingEnableAudio] !== 'False'}
                    onChange={(e) => setKey(SettingEnableAudio, e.target.checked ? 'True' : 'False')}
                  />
                  {t('AudioTitle')}
                  <span className="text-xs font-normal text-fc-secondary">
                    ({audioCodecTag[preset.outputType] ?? ''})
                  </span>
                </label>
              )}
              {videoQualityDesc !== null && has(SettingVideoQuality) && (
                <fieldset className="rounded border border-fc-controlBorder p-2">
                  <legend className="px-1 text-xs font-bold uppercase tracking-wide text-fc-secondary">
                    {t('VideoTitle')} ({videoCodecTag[preset.outputType] ?? ''})
                  </legend>
                  <div className="space-y-3">
                    <div>
                      <div className="mb-1 text-sm" title={t('VideoEncodingQualityTooltip')}>
                        {t('Quality')}
                      </div>
                      <TickSlider
                        value={num(SettingVideoQuality, videoQualityDesc.band[0])}
                        min={videoQualityDesc.min}
                        max={videoQualityDesc.max}
                        ticks={videoQualityDesc.ticks}
                        band={videoQualityDesc.band}
                        onChange={(v) => setKey(SettingVideoQuality, String(Math.round(v)))}
                        format={(v) => String(Math.round(v))}
                        ariaLabel={`${preset.outputType} ${t('Quality')}`}
                      />
                    </div>
                    {has(SettingVideoEncodingSpeed) && (
                      <label className="block text-sm">
                        <span title={t('VideoEncodingSpeedTooltip')}>{t('EncodingSpeed')}</span>
                        <select
                          className="fc-select mt-1 w-full rounded border border-fc-controlBorder bg-fc-button px-2 py-1"
                          value={settings[SettingVideoEncodingSpeed] ?? 'Medium'}
                          onChange={(e) =>
                            setKey(SettingVideoEncodingSpeed, e.target.value as VideoEncodingSpeed)
                          }
                        >
                          {VIDEO_ENCODING_SPEEDS.map((speed) => (
                            <option key={speed} value={speed}>
                              {enumDisplayName('VideoEncodingSpeed', speed)}
                            </option>
                          ))}
                        </select>
                      </label>
                    )}
                  </div>
                </fieldset>
              )}
              {bitrateDesc !== null && has(SettingAudioBitrate) && audioSectionEnabled && (
                <div>
                  <div className="mb-1 text-sm">{t('Quality')} · {t('AudioTitle')}</div>
                  <TickSlider
                    value={num(SettingAudioBitrate, bitrateDesc.band[0])}
                    min={bitrateDesc.min}
                    max={bitrateDesc.max}
                    ticks={bitrateDesc.ticks}
                    band={bitrateDesc.band}
                    onChange={(v) => setKey(SettingAudioBitrate, String(Math.round(v)))}
                    format={formatBitrate}
                    ariaLabel={`${preset.outputType} audio ${t('Quality')}`}
                  />
                </div>
              )}
            </>
          )}

          {/* ------------------------------------------------ Images (incl. Avif — bug fix) */}
          {isImage && (
            <fieldset className="rounded border border-fc-controlBorder p-2">
              <legend className="px-1 text-xs font-bold uppercase tracking-wide text-fc-secondary">
                {enumDisplayName('String', 'Image')}
              </legend>
              <div className="space-y-3">
                {has(SettingImageQuality) && (
                  <div>
                    <div className="mb-1 text-sm">{t('Quality')}</div>
                    <TickSlider
                      value={num(SettingImageQuality, 50)}
                      min={0}
                      max={100}
                      ticks={[0, 5, 10, 15, 20, 25, 30, 35, 40, 45, 50, 55, 60, 65, 70, 75, 80, 85, 90, 95, 100]}
                      band={[30, 100]}
                      onChange={(v) => setKey(SettingImageQuality, String(Math.round(v)))}
                      format={(v) => String(Math.round(v))}
                      ariaLabel={`${preset.outputType} ${t('Quality')}`}
                    />
                  </div>
                )}
                {renderScaleRotateClamp()}
              </div>
            </fieldset>
          )}

          {/* ------------------------------------------------ GIF */}
          {isGif && (
            <fieldset className="rounded border border-fc-controlBorder p-2">
              <legend className="px-1 text-xs font-bold uppercase tracking-wide text-fc-secondary">
                {enumDisplayName('String', 'Animated Image')}
              </legend>
              <div className="space-y-3">
                {has(SettingVideoFramesPerSecond) && (
                  <div>
                    <div className="mb-1 text-sm">{t('FramesPerSecond')}</div>
                    <TickSlider
                      value={num(SettingVideoFramesPerSecond, 15)}
                      min={1}
                      max={30}
                      ticks={[1, 5, 10, 15, 20, 25, 30]}
                      band={[10, 20]}
                      onChange={(v) => setKey(SettingVideoFramesPerSecond, String(Math.round(v)))}
                      format={(v) => String(Math.round(v))}
                      ariaLabel={t('FramesPerSecond')}
                    />
                  </div>
                )}
                {renderScaleRotateClamp()}
              </div>
            </fieldset>
          )}

          {/* ------------------------------------------------ Ico / Pdf: legacy EmptyDataTemplate
              (docs/03 § 4.4 — nothing seeded, nothing editable; the empty form IS the behavior).
              Only frozen catalog keys are rendered. */}
          {(preset.outputType === 'Ico' || preset.outputType === 'Pdf') && (
            <div className="rounded border border-fc-controlBorder bg-fc-button p-3 text-sm italic text-fc-secondary">
              {t('Preset')} · {t('Ok')}
            </div>
          )}
        </>
      )}
    </div>
  );

  function renderScaleRotateClamp(): JSX.Element {
    return (
      <>
        {has(SettingVideoScale) && (
          <div>
            <div className="mb-1 text-sm" title={t('VideoEncodingQualityTooltip')}>{t('Scale')}</div>
            <TickSlider
              value={num(SettingVideoScale, 1)}
              min={0.075}
              max={2}
              ticks={VIDEO_SCALE_TICKS}
              band={[0.75, 1.75]}
              onChange={(v) => setKey(SettingVideoScale, v.toLocaleString('en-US', { useGrouping: false }))}
              format={(v) => formatPercent(v, scaleDecimals)}
              ariaLabel={t('Scale')}
            />
          </div>
        )}
        {has(SettingImageScale) && (
          <div>
            <div className="mb-1 text-sm">{t('Scale')}</div>
            <TickSlider
              value={num(SettingImageScale, 1)}
              min={0.075}
              max={16}
              ticks={IMAGE_SCALE_TICKS}
              band={[0.5, 2]}
              onChange={(v) => setKey(SettingImageScale, v.toLocaleString('en-US', { useGrouping: false }))}
              format={(v) => formatPercent(v, 1)}
              ariaLabel={t('Scale')}
            />
          </div>
        )}
        {(has(SettingVideoRotation) || has(SettingImageRotation)) && (
          <div>
            <div className="mb-1 text-sm">{t('Rotate')}</div>
            <div className="flex gap-3">
              {ROTATION_VALUES.map((opt) => {
                const key = has(SettingVideoRotation) ? SettingVideoRotation : SettingImageRotation;
                return (
                  <label key={opt.value} className="flex items-center gap-1 text-sm" title={t(opt.tooltipKey)}>
                    <input
                      type="radio"
                      name={`rot-${preset.fullName}`}
                      checked={(settings[key] ?? '0') === opt.value}
                      onChange={() => setKey(key, opt.value)}
                    />
                    {t(opt.titleKey)}
                  </label>
                );
              })}
            </div>
          </div>
        )}
        {has(SettingImageClampSizePowerOf2) && (
          <label className="flex items-center gap-2 text-sm text-fc-text">
            <input
              type="checkbox"
              checked={settings[SettingImageClampSizePowerOf2] === 'True'}
              onChange={(e) => patchSettings({ [SettingImageClampSizePowerOf2]: e.target.checked ? 'True' : 'False' })}
            />
            {t('ClampToLowestPowerOfTwoSize')}
          </label>
        )}
        {has(SettingImageMaximumSize) && (
          <label className="block text-sm text-fc-text">
            {/* Raw settings-key label: v2.2 ships no UI for ImageMaximumSize (docs/03 § 4.4 —
                data-model only) and the frozen 154-key catalog has no string for it. */}
            <span>{SettingImageMaximumSize}</span>
            <input
              type="number"
              min={0}
              max={8192}
              step={1}
              className="fc-input mt-1 w-full rounded border border-fc-controlBorder bg-fc-button px-2 py-1"
              value={num(SettingImageMaximumSize, 0)}
              onChange={(e) => patchSettings({ [SettingImageMaximumSize]: String(Math.max(0, Math.trunc(Number(e.target.value) || 0))) })}
            />
          </label>
        )}
      </>
    );
  }
}
