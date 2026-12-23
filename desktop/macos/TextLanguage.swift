import Foundation
import NaturalLanguage

/// Recognizes the language of a text. Chinese, Japanese and Korean technical
/// writing is full of Latin commands and names, which can outweigh the
/// actual language for a statistical recognizer, so a fair share of those
/// scripts decides it.
enum TextLanguage {
    /// A BCP 47 code such as "en" or "zh-Hans", or nil when unclear.
    static func dominant(in text: String) -> String? {
        let sample = String(text.prefix(20_000))
        if let east = eastAsian(in: sample) { return east }
        let recognizer = NLLanguageRecognizer()
        recognizer.processString(sample)
        return recognizer.dominantLanguage.map(\.rawValue)
    }

    /// Whether a question is in a different language from a text, so words
    /// from it won't be found there. A short question is hard to place, so
    /// between two languages in Latin or similar scripts it takes a confident
    /// reading to say they differ.
    static func differs(question: String, from language: String?) -> Bool {
        guard let language else { return false }
        let book = primary(language)
        if let east = eastAsian(in: question) { return primary(east) != book }
        if ["zh", "ja", "ko"].contains(book) { return true }
        let recognizer = NLLanguageRecognizer()
        recognizer.processString(question)
        guard let (guess, confidence) = recognizer.languageHypotheses(withMaximum: 1).first else { return false }
        return confidence >= 0.8 && primary(guess.rawValue) != book
    }

    /// The language's name, such as "Chinese", for a prompt.
    static func name(of language: String) -> String {
        let english = Locale(identifier: "en")
        let name = english.localizedString(forLanguageCode: primary(language)) ?? language
        // The script decides which characters a Chinese book is written in.
        switch language.lowercased() {
        case let code where code.hasPrefix("zh") && (code.contains("hant") || code.hasSuffix("-tw") || code.hasSuffix("-hk")):
            return "Traditional \(name)"
        case let code where code.hasPrefix("zh"):
            return "Simplified \(name)"
        default:
            return name
        }
    }

    /// The language's name in that language, such as "English" or "中文".
    static func ownName(of language: String) -> String {
        Locale(identifier: language).localizedString(forLanguageCode: primary(language)) ?? language
    }

    /// The language to answer a question in: the question's own when it is
    /// plainly written in one, such as any question with Chinese in it or a
    /// sentence in English; otherwise, as for a bare term like "RAG", the
    /// book's main language. Nil when neither is known.
    static func answer(to question: String, bookLanguages: [String]) -> String? {
        if let east = eastAsian(in: question) { return east }
        let words = question.split { !$0.isLetter && !$0.isNumber }.count
        if words >= 3 {
            let recognizer = NLLanguageRecognizer()
            recognizer.processString(question)
            if let (guess, confidence) = recognizer.languageHypotheses(withMaximum: 1).first, confidence >= 0.8 {
                return guess.rawValue
            }
        }
        return bookLanguages.first
    }

    static func primary(_ language: String) -> String {
        String(language.split(whereSeparator: { $0 == "-" || $0 == "_" }).first ?? "").lowercased()
    }

    private static func eastAsian(in sample: String) -> String? {
        var letters = 0, han = 0, kana = 0, hangul = 0
        for scalar in sample.unicodeScalars where scalar.properties.isAlphabetic {
            letters += 1
            switch scalar.value {
            case 0x3040...0x30FF: kana += 1
            case 0xAC00...0xD7AF, 0x1100...0x11FF: hangul += 1
            default: if scalar.properties.isIdeographic { han += 1 }
            }
        }
        guard letters > 0, (han + kana + hangul) * 5 >= letters else { return nil }
        if hangul > han + kana { return "ko" }
        if kana * 10 >= han + kana { return "ja" }
        // Mixed with Latin text, the recognizer may not name a script; simplified is the more common.
        let recognizer = NLLanguageRecognizer()
        recognizer.languageConstraints = [.simplifiedChinese, .traditionalChinese]
        recognizer.processString(sample)
        return (recognizer.dominantLanguage ?? .simplifiedChinese).rawValue
    }
}
