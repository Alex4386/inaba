import Foundation
import InabaProto

/// The form an agent asks the person to fill in. Its fields come read from the agent's JSON schema by the host
/// (internal/threadlog); what is typed into them is put together here, as the person's locale writes numbers.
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

    /// Only a web page is opened: a link is the agent's, and javascript: or file: ones are not followed.
    public static func webURL(_ s: String) -> URL? {
        guard let u = URL(string: s), let scheme = u.scheme?.lowercased(), scheme == "http" || scheme == "https", u.host != nil else { return nil }
        return u
    }
}

extension FormSchema.Field {
    init(_ f: Inaba_V1_FormField) {
        self.init(key: f.key, type: f.type, title: f.hasTitle ? f.title : nil, description: f.hasDescription_p ? f.description_p : nil,
                  choices: f.hasChoices_p ? f.choices.map { .init(value: $0.value, title: $0.title, description: $0.hasDescription_p ? $0.description_p : nil) } : nil,
                  multiple: f.multiple)
    }
}
