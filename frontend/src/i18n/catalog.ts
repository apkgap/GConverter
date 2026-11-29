// GENERATED FILE — do not edit by hand.
// Source: docs/03_QUEUE_AND_SYSTEM_CONTRACT.md § 5.2 (normative English string table, 161 keys),
// pruned of the 7 orphan/dead keys from the § 5.2 audit (docs/00 § 9): Close, MoveUpSelectedPreset,
// MoveDownSelectedPreset, HardwareAccelerationModeD3D11Name, HardwareAccelerationModeDXVA2Name,
// HardwareAccelerationModeOpenCLName, HardwareAccelerationModeVulkanName. 161 − 7 = 154 legacy
// keys, plus 1 GConverter extension key(s) from the generator's EXTRA_KEYS
// (GroupOutputsIntoRunFolder) = 155 shipped.
// Regenerate with: node scripts/gen-i18n-keys.mjs   (frontend/scripts/gen-i18n-keys.mjs)

/** One of the 155 shipped resource keys — legacy resx names verbatim + GConverter extensions. */
export type I18nKey =
  | 'About'
  | 'Application'
  | 'ConversionPresets'
  | 'ConversionQueueTitle'
  | 'Diagnostics'
  | 'Settings'
  | 'UpgradeWindowTitle'
  | 'Preset'
  | 'PresetFolder'
  | 'NoPresetSelected'
  | 'AddNewPreset'
  | 'CreateANewFolder'
  | 'DuplicatePreset'
  | 'ImportPresets'
  | 'ExportSelectedPresets'
  | 'RemoveSelectedPreset'
  | 'Save'
  | 'Ok'
  | 'SeeChangeLog'
  | 'DonateButtonTitle'
  | 'DownloadAndInstallButtonTitle'
  | 'InstallButtonTitle'
  | 'CancelJobTooltip'
  | 'Help'
  | 'DiagnosticsButtonTooltip'
  | 'SettingsButtonTooltip'
  | 'ActionWhenConversionSucceedTitle'
  | 'ActionWhenConversionSucceedDescription'
  | 'GitHubButtonDescription'
  | 'IssueButtonDescription'
  | 'DocumentationButtonDescription'
  | 'WebsiteButtonDescription'
  | 'DonateDescription'
  | 'RecommendedBitrateRangeInBlue'
  | 'Mp3VbrDescription'
  | 'Mp3CbrDescription'
  | 'Wav8bitsDescription'
  | 'Wav16bitsDescription'
  | 'Wav24bitsDescription'
  | 'Wav32bitsDescription'
  | 'ChannelCountTitle'
  | 'ChannelCountTooltip'
  | 'MonoOption'
  | 'StereoOption'
  | 'SameChannelCountOption'
  | 'VideoEncodingQualityTooltip'
  | 'VideoEncodingSpeedTooltip'
  | 'ZeroDegreesRotationTitle'
  | 'ZeroDegreesRotationTooltip'
  | 'NinetyDegreesRotationTitle'
  | 'NinetyDegreesRotationTooltip'
  | 'OneEightyDegreesRotationTitle'
  | 'OneEightyDegreesRotationTooltip'
  | 'TwoSeventyDegreesRotationTitle'
  | 'TwoSeventyDegreesRotationTooltip'
  | 'AdvancedMode'
  | 'FFMPEGCustomArguments'
  | 'FFMPEGCustomArgumentsTooltip'
  | 'AudioTitle'
  | 'VideoTitle'
  | 'Encoding'
  | 'EncodingSpeed'
  | 'Quality'
  | 'Scale'
  | 'Rotate'
  | 'FramesPerSecond'
  | 'ClampToLowestPowerOfTwoSize'
  | 'FileNameTemplate'
  | 'InputExample'
  | 'OutputExample'
  | 'OutputFormat'
  | 'InputFormats'
  | 'PresetName'
  | 'PresetFolderName'
  | 'ConvertedFrom'
  | 'Language'
  | 'MaximumNumberOfSimultaneousConversions'
  | 'AutomaticallyExitWhenAllConversionsFinished'
  | 'ExitWaitingDuration'
  | 'AutomaticallyCheckForUpdates'
  | 'CopyFilesInClipboardAfterConversion'
  | 'HardwareAccelerationMode'
  | 'DefaultPresetName'
  | 'DefaultFolderName'
  | 'ConversionArchives'
  | 'OutputFileNameTemplateSample'
  | 'InputPostConversionActionNoneName'
  | 'InputPostConversionActionMoveInArchiveFolderName'
  | 'InputPostConversionActionDeleteName'
  | 'VideoEncodingSpeedUltraFastName'
  | 'VideoEncodingSpeedSuperFastName'
  | 'VideoEncodingSpeedVeryFastName'
  | 'VideoEncodingSpeedFasterName'
  | 'VideoEncodingSpeedFastName'
  | 'VideoEncodingSpeedMediumName'
  | 'VideoEncodingSpeedSlowName'
  | 'VideoEncodingSpeedSlowerName'
  | 'VideoEncodingSpeedVerySlowName'
  | 'StringAudioName'
  | 'StringVideoName'
  | 'StringImageName'
  | 'StringAnimatedImageName'
  | 'StringDocumentName'
  | 'StringMiscName'
  | 'HardwareAccelerationModeOffName'
  | 'HardwareAccelerationModeCUDAName'
  | 'HardwareAccelerationModeAMFName'
  | 'ConversionStatePrepareConversion'
  | 'ConversionStateInQueue'
  | 'ConversionStateReadIntputImage'
  | 'ConversionStateReadDocument'
  | 'ConversionStateConversion'
  | 'ConversionStateExtraction'
  | 'ConversionStateDone'
  | 'ConversionStateFailed'
  | 'ApplicationWillTerminateInMultipleSeconds'
  | 'ApplicationWillTerminateInOneSecond'
  | 'ApplicationIsTerminating'
  | 'UpgradeAvailable'
  | 'DownloadAndInstallButtonDescription'
  | 'InstallButtonDescription'
  | 'UpgradeDownloadInProgress'
  | 'DownloadingChangeLog'
  | 'FileConverterStartHelp1'
  | 'FileConverterStartHelp2'
  | 'FileConverterStartHelp3'
  | 'LicenceHeader1'
  | 'LicenceHeader2'
  | 'LicenceHeader3'
  | 'Error'
  | 'ErrorCanceled'
  | 'ErrorCantFindFFMPEG'
  | 'ErrorCDAExtractionFailed'
  | 'ErrorCDDriveNotReady'
  | 'ErrorFailedToLaunchFFMPEG'
  | 'ErrorFailToCreateOutputPathFolders'
  | 'ErrorFailToGenerateUniqueOutputPath'
  | 'ErrorFailToReadCDDrive'
  | 'ErrorFailToRetrieveInputPathDriveLetter'
  | 'ErrorFailToRetrieveTrackNumber'
  | 'ErrorFailToUseCDDriveOpen'
  | 'ErrorInputTypeIncompatibleWithOutputType'
  | 'ErrorInvalidOutputPath'
  | 'ErrorUnsupportedOutputFormat'
  | 'ErrorCantFindOutputFiles'
  | 'ErrorConversionFailedWithOutput'
  | 'ErrorDuringJobInitialization'
  | 'ErrorCantLoadSettings'
  | 'ErrorMicrosoftOfficeIsNotAvailable'
  | 'ErrorUnableToUseMicrosoftOffice'
  | 'ErrorMicrosoftExcelIsNotAvailable'
  | 'ErrorMicrosoftPowerPointIsNotAvailable'
  | 'ErrorMicrosoftWordIsNotAvailable'
  | 'OutputFilePathTemplateHelp'
  | 'GroupOutputsIntoRunFolder';

/** The full shipped key list: § 5.2 document order, GConverter extensions last. */
export const I18N_KEYS: readonly I18nKey[] = [
  'About',
  'Application',
  'ConversionPresets',
  'ConversionQueueTitle',
  'Diagnostics',
  'Settings',
  'UpgradeWindowTitle',
  'Preset',
  'PresetFolder',
  'NoPresetSelected',
  'AddNewPreset',
  'CreateANewFolder',
  'DuplicatePreset',
  'ImportPresets',
  'ExportSelectedPresets',
  'RemoveSelectedPreset',
  'Save',
  'Ok',
  'SeeChangeLog',
  'DonateButtonTitle',
  'DownloadAndInstallButtonTitle',
  'InstallButtonTitle',
  'CancelJobTooltip',
  'Help',
  'DiagnosticsButtonTooltip',
  'SettingsButtonTooltip',
  'ActionWhenConversionSucceedTitle',
  'ActionWhenConversionSucceedDescription',
  'GitHubButtonDescription',
  'IssueButtonDescription',
  'DocumentationButtonDescription',
  'WebsiteButtonDescription',
  'DonateDescription',
  'RecommendedBitrateRangeInBlue',
  'Mp3VbrDescription',
  'Mp3CbrDescription',
  'Wav8bitsDescription',
  'Wav16bitsDescription',
  'Wav24bitsDescription',
  'Wav32bitsDescription',
  'ChannelCountTitle',
  'ChannelCountTooltip',
  'MonoOption',
  'StereoOption',
  'SameChannelCountOption',
  'VideoEncodingQualityTooltip',
  'VideoEncodingSpeedTooltip',
  'ZeroDegreesRotationTitle',
  'ZeroDegreesRotationTooltip',
  'NinetyDegreesRotationTitle',
  'NinetyDegreesRotationTooltip',
  'OneEightyDegreesRotationTitle',
  'OneEightyDegreesRotationTooltip',
  'TwoSeventyDegreesRotationTitle',
  'TwoSeventyDegreesRotationTooltip',
  'AdvancedMode',
  'FFMPEGCustomArguments',
  'FFMPEGCustomArgumentsTooltip',
  'AudioTitle',
  'VideoTitle',
  'Encoding',
  'EncodingSpeed',
  'Quality',
  'Scale',
  'Rotate',
  'FramesPerSecond',
  'ClampToLowestPowerOfTwoSize',
  'FileNameTemplate',
  'InputExample',
  'OutputExample',
  'OutputFormat',
  'InputFormats',
  'PresetName',
  'PresetFolderName',
  'ConvertedFrom',
  'Language',
  'MaximumNumberOfSimultaneousConversions',
  'AutomaticallyExitWhenAllConversionsFinished',
  'ExitWaitingDuration',
  'AutomaticallyCheckForUpdates',
  'CopyFilesInClipboardAfterConversion',
  'HardwareAccelerationMode',
  'DefaultPresetName',
  'DefaultFolderName',
  'ConversionArchives',
  'OutputFileNameTemplateSample',
  'InputPostConversionActionNoneName',
  'InputPostConversionActionMoveInArchiveFolderName',
  'InputPostConversionActionDeleteName',
  'VideoEncodingSpeedUltraFastName',
  'VideoEncodingSpeedSuperFastName',
  'VideoEncodingSpeedVeryFastName',
  'VideoEncodingSpeedFasterName',
  'VideoEncodingSpeedFastName',
  'VideoEncodingSpeedMediumName',
  'VideoEncodingSpeedSlowName',
  'VideoEncodingSpeedSlowerName',
  'VideoEncodingSpeedVerySlowName',
  'StringAudioName',
  'StringVideoName',
  'StringImageName',
  'StringAnimatedImageName',
  'StringDocumentName',
  'StringMiscName',
  'HardwareAccelerationModeOffName',
  'HardwareAccelerationModeCUDAName',
  'HardwareAccelerationModeAMFName',
  'ConversionStatePrepareConversion',
  'ConversionStateInQueue',
  'ConversionStateReadIntputImage',
  'ConversionStateReadDocument',
  'ConversionStateConversion',
  'ConversionStateExtraction',
  'ConversionStateDone',
  'ConversionStateFailed',
  'ApplicationWillTerminateInMultipleSeconds',
  'ApplicationWillTerminateInOneSecond',
  'ApplicationIsTerminating',
  'UpgradeAvailable',
  'DownloadAndInstallButtonDescription',
  'InstallButtonDescription',
  'UpgradeDownloadInProgress',
  'DownloadingChangeLog',
  'FileConverterStartHelp1',
  'FileConverterStartHelp2',
  'FileConverterStartHelp3',
  'LicenceHeader1',
  'LicenceHeader2',
  'LicenceHeader3',
  'Error',
  'ErrorCanceled',
  'ErrorCantFindFFMPEG',
  'ErrorCDAExtractionFailed',
  'ErrorCDDriveNotReady',
  'ErrorFailedToLaunchFFMPEG',
  'ErrorFailToCreateOutputPathFolders',
  'ErrorFailToGenerateUniqueOutputPath',
  'ErrorFailToReadCDDrive',
  'ErrorFailToRetrieveInputPathDriveLetter',
  'ErrorFailToRetrieveTrackNumber',
  'ErrorFailToUseCDDriveOpen',
  'ErrorInputTypeIncompatibleWithOutputType',
  'ErrorInvalidOutputPath',
  'ErrorUnsupportedOutputFormat',
  'ErrorCantFindOutputFiles',
  'ErrorConversionFailedWithOutput',
  'ErrorDuringJobInitialization',
  'ErrorCantLoadSettings',
  'ErrorMicrosoftOfficeIsNotAvailable',
  'ErrorUnableToUseMicrosoftOffice',
  'ErrorMicrosoftExcelIsNotAvailable',
  'ErrorMicrosoftPowerPointIsNotAvailable',
  'ErrorMicrosoftWordIsNotAvailable',
  'OutputFilePathTemplateHelp',
  'GroupOutputsIntoRunFolder',
];

/**
 * Canonical English dictionary (values verbatim from docs/03 § 5.2 + the GConverter EXTRA_KEYS
 * appended by this generator). Doubles as the frontend fallback when a locale JSON catalog from
 * assets/i18n is missing or fails to load.
 */
export const EN_VALUES: Readonly<Record<I18nKey, string>> = {
  'About': "About",
  'Application': "Application",
  'ConversionPresets': "Conversion Presets",
  'ConversionQueueTitle': "Files to convert",
  'Diagnostics': "Logs",
  'Settings': "Settings",
  'UpgradeWindowTitle': "File Converter Updates",
  'Preset': "Preset",
  'PresetFolder': "Folder",
  'NoPresetSelected': "No preset selected",
  'AddNewPreset': "New preset",
  'CreateANewFolder': "New folder",
  'DuplicatePreset': "Duplicate preset",
  'ImportPresets': "Import",
  'ExportSelectedPresets': "Export",
  'RemoveSelectedPreset': "Delete",
  'Save': "Save",
  'Ok': "Ok",
  'SeeChangeLog': "See change log ...",
  'DonateButtonTitle': "Donate",
  'DownloadAndInstallButtonTitle': "Install when I exit File Converter",
  'InstallButtonTitle': "Install when I exit File Converter",
  'CancelJobTooltip': "Cancel",
  'Help': "help ?",
  'DiagnosticsButtonTooltip': "Logs",
  'SettingsButtonTooltip': "Settings",
  'ActionWhenConversionSucceedTitle': "Action when conversion succeed",
  'ActionWhenConversionSucceedDescription': "Allow you to choose what you want to do with your input files if the conversion succeed",
  'GitHubButtonDescription': "Open GitHub project page",
  'IssueButtonDescription': "Report an issue",
  'DocumentationButtonDescription': "Open documentation",
  'WebsiteButtonDescription': "Open File Converter website",
  'DonateDescription': "Don't forget to reward my work if you like it :)",
  'RecommendedBitrateRangeInBlue': "Recommended bitrate range in blue",
  'Mp3VbrDescription': "Variable bitrate encoding",
  'Mp3CbrDescription': "Constant bitrate encoding",
  'Wav8bitsDescription': "PCM signed 8-bit little-endian",
  'Wav16bitsDescription': "PCM signed 16-bit little-endian",
  'Wav24bitsDescription': "PCM signed 24-bit little-endian",
  'Wav32bitsDescription': "PCM signed 32-bit little-endian",
  'ChannelCountTitle': "Channel count :",
  'ChannelCountTooltip': "Change the number of channels of the input file.",
  'MonoOption': "Mono",
  'StereoOption': "Stereo",
  'SameChannelCountOption': "Same than input file",
  'VideoEncodingQualityTooltip': "Define the ratio 'file size' versus 'video quality'. A lower value will give you a smaller file, a greater value give you a better video quality.",
  'VideoEncodingSpeedTooltip': "Define the ratio 'file size' versus 'compression duration'. A slow compression will give you a smaller file (for the same video quality) than a faster compression.",
  'ZeroDegreesRotationTitle': "None",
  'ZeroDegreesRotationTooltip': "No rotation",
  'NinetyDegreesRotationTitle': "90°",
  'NinetyDegreesRotationTooltip': "90° counter clockwise rotation",
  'OneEightyDegreesRotationTitle': "180°",
  'OneEightyDegreesRotationTooltip': "180° rotation",
  'TwoSeventyDegreesRotationTitle': "270°",
  'TwoSeventyDegreesRotationTooltip': "90° clockwise rotation",
  'AdvancedMode': "Advanced mode",
  'FFMPEGCustomArguments': "Custom Arguments",
  'FFMPEGCustomArgumentsTooltip': "Custom FFMPEG command line arguments",
  'AudioTitle': "Audio",
  'VideoTitle': "Video",
  'Encoding': "Encoding :",
  'EncodingSpeed': "Encoding speed :",
  'Quality': "Quality :",
  'Scale': "Scale :",
  'Rotate': "Rotate :",
  'FramesPerSecond': "Frames per second :",
  'ClampToLowestPowerOfTwoSize': "Clamp to lowest power of 2 size",
  'FileNameTemplate': "File name template",
  'InputExample': "Input example",
  'OutputExample': "Output",
  'OutputFormat': "Output format",
  'InputFormats': "Input formats",
  'PresetName': "Preset Name",
  'PresetFolderName': "Folder Name",
  'ConvertedFrom': "Converted from",
  'Language': "Language",
  'MaximumNumberOfSimultaneousConversions': "Maximum number of simultaneous conversions",
  'AutomaticallyExitWhenAllConversionsFinished': "Automatically exit when all conversions finished",
  'ExitWaitingDuration': "Waiting duration before application exit",
  'AutomaticallyCheckForUpdates': "Automatically check for updates when File Converter starts",
  'CopyFilesInClipboardAfterConversion': "Copy files in clipboard after conversion",
  'HardwareAccelerationMode': "Hardware acceleration mode",
  'DefaultPresetName': "New preset",
  'DefaultFolderName': "New folder",
  'ConversionArchives': "Conversion Archives",
  'OutputFileNameTemplateSample': "C:\\Music\\Artist\\Album\\Song.wav",
  'InputPostConversionActionNoneName': "None",
  'InputPostConversionActionMoveInArchiveFolderName': "Move in an archive folder",
  'InputPostConversionActionDeleteName': "Delete",
  'VideoEncodingSpeedUltraFastName': "Ultra Fast",
  'VideoEncodingSpeedSuperFastName': "Super Fast",
  'VideoEncodingSpeedVeryFastName': "Very Fast",
  'VideoEncodingSpeedFasterName': "Faster",
  'VideoEncodingSpeedFastName': "Fast",
  'VideoEncodingSpeedMediumName': "Medium",
  'VideoEncodingSpeedSlowName': "Slow",
  'VideoEncodingSpeedSlowerName': "Slower",
  'VideoEncodingSpeedVerySlowName': "Very Slow",
  'StringAudioName': "Audio",
  'StringVideoName': "Video",
  'StringImageName': "Image",
  'StringAnimatedImageName': "Animated Image",
  'StringDocumentName': "Document",
  'StringMiscName': "Misc",
  'HardwareAccelerationModeOffName': "Off",
  'HardwareAccelerationModeCUDAName': "CUDA (Nvidia)",
  'HardwareAccelerationModeAMFName': "Advanced Media Framework (AMD)",
  'ConversionStatePrepareConversion': "Prepare conversion",
  'ConversionStateInQueue': "In queue",
  'ConversionStateReadIntputImage': "Read input image",
  'ConversionStateReadDocument': "Read document",
  'ConversionStateConversion': "Conversion",
  'ConversionStateExtraction': "Extraction",
  'ConversionStateDone': "Done",
  'ConversionStateFailed': "Failed",
  'ApplicationWillTerminateInMultipleSeconds': "The application will automatically terminate in {0} seconds.",
  'ApplicationWillTerminateInOneSecond': "The application will automatically terminate in 1 second.",
  'ApplicationIsTerminating': "The application is terminating.",
  'UpgradeAvailable': "An update for File Converter is available. It is strongly recommended that you install it as soon as possible!",
  'DownloadAndInstallButtonDescription': "The update will be downloaded in background, and installed once you exit File Converter.",
  'InstallButtonDescription': "The update has been downloaded. Exit File Converter and install the update now.",
  'UpgradeDownloadInProgress': "Upgrade download in progress...",
  'DownloadingChangeLog': "###Downloading change log ...",
  'FileConverterStartHelp1': "File Converter is a shell extension.",
  'FileConverterStartHelp2': "That means it is integrated into the Windows explorer.",
  'FileConverterStartHelp3': "To use File Converter please open the explorer and right-click on any file you like to bring up the context menu where you will find File Converter commands (see the readme file to see the list of compatible file formats).",
  'LicenceHeader1': "**This program is free software**.",
  'LicenceHeader2': "You can redistribute it and/or modify it under the terms of the GNU General Public License.",
  'LicenceHeader3': "This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY. See the GNU General Public License (available in the installation folder: `LICENSE.md`) for more details.",
  'Error': "Error",
  'ErrorCanceled': "Canceled.",
  'ErrorCantFindFFMPEG': "Fail to find ffmpeg executable. You should try to reinstall the application.",
  'ErrorCDAExtractionFailed': "Audio CD track extraction failed.",
  'ErrorCDDriveNotReady': "CD drive is not ready.",
  'ErrorFailedToLaunchFFMPEG': "Fail to launch ffmpeg.",
  'ErrorFailToCreateOutputPathFolders': "Fail to create output path folders.",
  'ErrorFailToGenerateUniqueOutputPath': "Fail to generate a unique output file path.",
  'ErrorFailToReadCDDrive': "Fail to read cd drive '{0}'.",
  'ErrorFailToRetrieveInputPathDriveLetter': "Fail to retrieve input path drive letter.",
  'ErrorFailToRetrieveTrackNumber': "Fail to retrieve track number from the cda input path.",
  'ErrorFailToUseCDDriveOpen': "Fail to use the CD drive because it is opened.",
  'ErrorInputTypeIncompatibleWithOutputType': "The input file type is not compatible with the selected output file type.",
  'ErrorInvalidOutputPath': "Invalid output path generated by output file path template.",
  'ErrorUnsupportedOutputFormat': "Unsupported output format '{0}'.",
  'ErrorCantFindOutputFiles': "Can't find the output file(s).",
  'ErrorConversionFailedWithOutput': "The conversion job failed but there is an output file that does exists.",
  'ErrorDuringJobInitialization': "Error during conversion job initialization.",
  'ErrorCantLoadSettings': "Can't load file converter user settings. Do you want to fall back to default settings ?",
  'ErrorMicrosoftOfficeIsNotAvailable': "Microsoft Office must be installed in order to convert Office documents.",
  'ErrorUnableToUseMicrosoftOffice': "Fail to open document with Microsoft Office (check if your licence/installation is valid).",
  'ErrorMicrosoftExcelIsNotAvailable': "Microsoft Excel must be installed in order to convert Excel documents.",
  'ErrorMicrosoftPowerPointIsNotAvailable': "Microsoft PowerPoint must be installed in order to convert PowerPoint documents.",
  'ErrorMicrosoftWordIsNotAvailable': "Microsoft Word must be installed in order to convert Word documents.",
  'OutputFilePathTemplateHelp': "(p): input file path\n(f): input filename\n(o): output extension type\n(i): input extension type\n(d0): input parent folder\n(d1): input sub parent folder\n...\n(n:i): page number index\n(n:c): total page count\n\nSpecial paths:\n(p:d): my documents path\n(p:m): my music path\n(p:v): my videos path\n(p:p): my pictures path\n\nuse maj for uppercase version",
  'GroupOutputsIntoRunFolder': "Group outputs into a folder per conversion",
};
