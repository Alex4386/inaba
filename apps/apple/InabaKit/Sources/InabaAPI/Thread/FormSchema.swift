import Foundation
import InabaProto

/// The form an agent asks the person to fill in, from its JSON schema (web/src/components/form-request.tsx).
public enum FormSchema {
    public struct Choice: Equatable, Sendable, Hashable {
        public var value: String
        public var title: String
        public var description: String?
    }

    public struct Field: Equatable, Sendable, Identifiable {
        public var key: String
        public var type: String
        public var title: String?
        public var description: String?
        public var choices: [Choice]?
        public var multiple: Bool
        public var id: String { key }
        public var label: String { title ?? key }
        public var numeric: Bool { type == "number" || type == "integer" }
    }

    static func string(_ v: Google_Protobuf_Value?) -> String? {
        if case .stringValue(let s) = v?.kind { s } else { nil }
    }

    static func object(_ v: Google_Protobuf_Value?) -> Google_Protobuf_Struct? {
        if case .structValue(let s) = v?.kind { s } else { nil }
    }

    /// The choices of a oneOf/anyOf of titled consts, or of an enum.
    static func choices(_ p: Google_Protobuf_Struct?) -> [Choice]? {
        guard let p else { return nil }
        let titled: [Google_Protobuf_Value]? = ["oneOf", "anyOf"].lazy.compactMap { key -> [Google_Protobuf_Value]? in
            if case .listValue(let l) = p.fields[key]?.kind { l.values } else { nil }
        }.first
        if let titled {
            return titled.compactMap { v in
                let o = object(v)
                guard let value = string(o?.fields["const"]) else { return nil }
                return Choice(value: value, title: string(o?.fields["title"]) ?? value, description: string(o?.fields["description"]))
            }
        }
        if case .listValue(let l) = p.fields["enum"]?.kind {
            return l.values.compactMap { string($0).map { Choice(value: $0, title: $0) } }
        }
        return nil
    }

    /// The form's fields. Only flat properties, as ACP forms have.
    /// shortcut: a Struct keeps no order, so fields go by key (question_0 before question_1), not as the agent listed them.
    public static func fields(_ schema: Google_Protobuf_Struct) -> [Field] {
        let properties = object(schema.fields["properties"])?.fields ?? [:]
        return properties.keys.sorted { $0.localizedStandardCompare($1) == .orderedAscending }.compactMap { key in
            guard let p = object(properties[key]) else { return nil }
            let type = string(p.fields["type"]) ?? "string"
            let multiple = type == "array"
            return Field(key: key, type: type, title: string(p.fields["title"]), description: string(p.fields["description"]),
                         choices: choices(multiple ? object(p.fields["items"]) : p), multiple: multiple)
        }
    }

    /// What a person typed or picked for a field.
    public enum Answer: Equatable, Sendable {
        case text(String)
        case flag(Bool)
        case picks([String])
    }

    /// The answers worth sending: empty strings and empty picks are left out, so the agent reads them as skipped.
    /// A number is read as the person's locale writes it (the decimal pad types "1,5" in many); one that does not
    /// read as a finite number goes as the text typed, as NaN cannot be written in JSON.
    public static func content(_ fields: [Field], _ answers: [String: Answer], locale: Locale = .current) -> Google_Protobuf_Struct {
        var out = Google_Protobuf_Struct()
        for f in fields {
            switch answers[f.key] {
            case .text(let s) where !s.isEmpty:
                let n = f.numeric ? (try? Double(s, format: .number.locale(locale))) ?? Double(s) : nil
                out.fields[f.key] = if let n, n.isFinite { Google_Protobuf_Value(numberValue: n) } else { Google_Protobuf_Value(stringValue: s) }
            case .flag(let b):
                out.fields[f.key] = Google_Protobuf_Value(boolValue: b)
            case .picks(let l) where !l.isEmpty:
                out.fields[f.key] = Google_Protobuf_Value(listValue: Google_Protobuf_ListValue(values: l.map { Google_Protobuf_Value(stringValue: $0) }))
            default:
                break
            }
        }
        return out
    }

    /// A value as a line of text: a list joined, a number as written.
    static func shown(_ v: Google_Protobuf_Value?) -> String {
        switch v?.kind {
        case .stringValue(let s): s
        case .boolValue(let b): b ? "true" : "false"
        case .numberValue(let n): n == n.rounded() && abs(n) < 1e15 ? String(Int64(n)) : String(n)
        case .listValue(let l): l.values.map(shown).joined(separator: ", ")
        default: ""
        }
    }

    // The free-text "Other" box Claude's AskUserQuestion puts after each question, question_<n>_custom.
    static let customSuffix = "_custom"

    /// Each question of an answered form with what was answered to it. A question's own "Other" box counts
    /// toward its answer; a lone question is the form's message, and one of several is its description when it
    /// is a pick (the header is its title).
    public static func pairs(message: String, fields: [Field], content: Google_Protobuf_Struct?) -> [(question: String, answer: String)] {
        let keys = Set(fields.map(\.key))
        let asked = fields.filter { !($0.key.hasSuffix(customSuffix) && keys.contains(String($0.key.dropLast(customSuffix.count)))) }
        return asked.compactMap { f in
            let answer = [shown(content?.fields[f.key]), shown(content?.fields[f.key + customSuffix])].filter { !$0.isEmpty }.joined(separator: ", ")
            guard !answer.isEmpty else { return nil }
            let lone = asked.count == 1 && !message.isEmpty ? message : nil
            let question = lone ?? (f.choices != nil ? f.description : nil) ?? f.title ?? f.description ?? f.key
            return (question, answer)
        }
    }

    /// Only a web page is opened: the URL is the agent's, and javascript: or file: ones are not followed.
    public static func webURL(_ s: String) -> URL? {
        guard let u = URL(string: s), let scheme = u.scheme?.lowercased(), scheme == "http" || scheme == "https", u.host != nil else { return nil }
        return u
    }
}
