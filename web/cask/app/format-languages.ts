import type { components } from "@/lib/generated/api";

const names: Record<string, string> = {
  original: "Original language", und: "Unknown",
  "af": "Afrikaans",
  "sq": "Albanian",
  "ar": "Arabic",
  "az": "Azerbaijani",
  "bn": "Bengali",
  "bs": "Bosnian",
  "bg": "Bulgarian",
  "ca": "Catalan",
  "zh": "Chinese",
  "hr": "Croatian",
  "cs": "Czech",
  "da": "Danish",
  "nl": "Dutch",
  "en": "English",
  "et": "Estonian",
  "fi": "Finnish",
  "nl-be": "Flemish",
  "fr": "French",
  "ka": "Georgian",
  "de": "German",
  "el": "Greek",
  "gu": "Gujarati",
  "he": "Hebrew",
  "hi": "Hindi",
  "hu": "Hungarian",
  "is": "Icelandic",
  "id": "Indonesian",
  "ga": "Irish",
  "it": "Italian",
  "ja": "Japanese",
  "kn": "Kannada",
  "ko": "Korean",
  "lv": "Latvian",
  "lt": "Lithuanian",
  "mk": "Macedonian",
  "ms": "Malay",
  "ml": "Malayalam",
  "mr": "Marathi",
  "mn": "Mongolian",
  "no": "Norwegian",
  "fa": "Persian",
  "pl": "Polish",
  "pt": "Portuguese",
  "pt-br": "Portuguese (Brazil)",
  "pa": "Punjabi",
  "ro": "Romanian",
  "rm": "Romansh",
  "ru": "Russian",
  "sr": "Serbian",
  "sk": "Slovak",
  "sl": "Slovenian",
  "es": "Spanish",
  "es-419": "Spanish (Latino)",
  "sv": "Swedish",
  "tl": "Tagalog",
  "ta": "Tamil",
  "te": "Telugu",
  "th": "Thai",
  "tr": "Turkish",
  "uk": "Ukrainian",
  "ur": "Urdu",
  "uz": "Uzbek",
  "vi": "Vietnamese",
};

export const languageChoices = Object.keys(names);
export const releaseLanguages = languageChoices.filter(code => code !== "und");

export function usesReleaseLanguage(limits: components["schemas"]["QualityLimits"], code?: string) {
  return (!!limits.release_language && (!code || limits.release_language === code)) ||
    limits.formats?.some(f => f.conditions?.some(c => c.kind === "language" && (!code || c.value === code)));
}

export function languageName(code: string) {
  return Object.hasOwn(names, code) ? names[code] : code;
}
