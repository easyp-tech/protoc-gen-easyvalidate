use std::collections::BTreeMap;
use std::path::PathBuf;

use easyvalidate_runtime::{
    is_address, is_email, is_host_and_port, is_hostname, is_http_header_name, is_http_header_value,
    is_ip, is_ip_prefix, is_ip_prefix_check, is_ip_version, is_ip_with_prefixlen, is_ipv4,
    is_ipv4_prefix, is_ipv4_with_prefixlen, is_ipv6, is_ipv6_prefix, is_ipv6_with_prefixlen,
    is_protobuf_dot_fqn, is_protobuf_fqn, is_tuuid, is_ulid, is_uri, is_uri_ref, is_uuid,
    is_valid_utf8, utf8_byte_len, utf8_len,
};

#[derive(Debug)]
enum JsonVal {
    Object(BTreeMap<String, JsonVal>),
    Array(Vec<JsonVal>),
    String(String),
    Number(i64),
    Bool(bool),
    Null,
}

impl JsonVal {
    fn as_object(&self) -> &BTreeMap<String, JsonVal> {
        match self {
            JsonVal::Object(m) => m,
            other => panic!("expected JSON object, got {other:?}"),
        }
    }

    fn as_array(&self) -> &[JsonVal] {
        match self {
            JsonVal::Array(a) => a,
            other => panic!("expected JSON array, got {other:?}"),
        }
    }

    fn as_str(&self) -> &str {
        match self {
            JsonVal::String(s) => s,
            other => panic!("expected JSON string, got {other:?}"),
        }
    }

    fn as_i64(&self) -> i64 {
        match self {
            JsonVal::Number(n) => *n,
            other => panic!("expected JSON integer, got {other:?}"),
        }
    }

    fn as_bool(&self) -> bool {
        match self {
            JsonVal::Bool(b) => *b,
            other => panic!("expected JSON bool, got {other:?}"),
        }
    }
}

struct JsonParser<'a> {
    src: &'a [u8],
    pos: usize,
}

impl<'a> JsonParser<'a> {
    fn new(src: &'a str) -> Self {
        Self {
            src: src.as_bytes(),
            pos: 0,
        }
    }

    fn skip_ws(&mut self) {
        while self.pos < self.src.len()
            && matches!(self.src[self.pos], b' ' | b'\t' | b'\r' | b'\n')
        {
            self.pos += 1;
        }
    }

    fn peek(&mut self) -> u8 {
        self.skip_ws();
        self.src[self.pos]
    }

    fn expect(&mut self, ch: u8) {
        self.skip_ws();
        assert_eq!(self.src[self.pos], ch, "at offset {}", self.pos);
        self.pos += 1;
    }

    fn parse_value(&mut self) -> JsonVal {
        match self.peek() {
            b'{' => self.parse_object(),
            b'[' => self.parse_array(),
            b'"' => JsonVal::String(self.parse_string()),
            b't' => {
                assert!(self.src[self.pos..].starts_with(b"true"));
                self.pos += 4;
                JsonVal::Bool(true)
            }
            b'f' => {
                assert!(self.src[self.pos..].starts_with(b"false"));
                self.pos += 5;
                JsonVal::Bool(false)
            }
            b'n' => {
                assert!(self.src[self.pos..].starts_with(b"null"));
                self.pos += 4;
                JsonVal::Null
            }
            b'-' | b'0'..=b'9' => JsonVal::Number(self.parse_i64()),
            other => panic!("unexpected JSON byte 0x{other:02x} at {}", self.pos),
        }
    }

    fn parse_object(&mut self) -> JsonVal {
        self.expect(b'{');
        let mut map = BTreeMap::new();
        if self.peek() == b'}' {
            self.pos += 1;
            return JsonVal::Object(map);
        }
        loop {
            let key = self.parse_string();
            self.expect(b':');
            let val = self.parse_value();
            map.insert(key, val);
            match self.peek() {
                b',' => self.pos += 1,
                b'}' => {
                    self.pos += 1;
                    break;
                }
                other => panic!("expected ',' or '}}', got 0x{other:02x} at {}", self.pos),
            }
        }
        JsonVal::Object(map)
    }

    fn parse_array(&mut self) -> JsonVal {
        self.expect(b'[');
        let mut items = Vec::new();
        if self.peek() == b']' {
            self.pos += 1;
            return JsonVal::Array(items);
        }
        loop {
            items.push(self.parse_value());
            match self.peek() {
                b',' => self.pos += 1,
                b']' => {
                    self.pos += 1;
                    break;
                }
                other => panic!("expected ',' or ']', got 0x{other:02x} at {}", self.pos),
            }
        }
        JsonVal::Array(items)
    }

    fn parse_hex4(&mut self) -> u16 {
        let slice = &self.src[self.pos..self.pos + 4];
        self.pos += 4;
        let s = std::str::from_utf8(slice).expect("valid hex digits");
        u16::from_str_radix(s, 16).expect("valid u16 hex")
    }

    fn parse_string(&mut self) -> String {
        self.expect(b'"');
        let mut out = String::new();
        while self.pos < self.src.len() {
            let b = self.src[self.pos];
            if b == b'"' {
                self.pos += 1;
                return out;
            }
            if b == b'\\' {
                self.pos += 1;
                let esc = self.src[self.pos];
                self.pos += 1;
                match esc {
                    b'"' => out.push('"'),
                    b'\\' => out.push('\\'),
                    b'/' => out.push('/'),
                    b'b' => out.push('\u{0008}'),
                    b'f' => out.push('\u{000C}'),
                    b'n' => out.push('\n'),
                    b'r' => out.push('\r'),
                    b't' => out.push('\t'),
                    b'u' => {
                        let code = self.parse_hex4();
                        if (0xD800..=0xDBFF).contains(&code) {
                            assert_eq!(&self.src[self.pos..self.pos + 2], b"\\u");
                            self.pos += 2;
                            let low = self.parse_hex4();
                            assert!((0xDC00..=0xDFFF).contains(&low));
                            let combined = 0x10000
                                + ((u32::from(code) - 0xD800) << 10)
                                + (u32::from(low) - 0xDC00);
                            out.push(char::from_u32(combined).expect("valid scalar"));
                        } else {
                            out.push(char::from_u32(u32::from(code)).expect("valid scalar"));
                        }
                    }
                    other => panic!("unsupported JSON escape \\x{other:02x}"),
                }
            } else {
                let rest = std::str::from_utf8(&self.src[self.pos..]).expect("UTF-8 JSON");
                let ch = rest.chars().next().expect("non-empty");
                out.push(ch);
                self.pos += ch.len_utf8();
            }
        }
        panic!("unterminated JSON string");
    }

    fn parse_i64(&mut self) -> i64 {
        self.skip_ws();
        let start = self.pos;
        if self.src[self.pos] == b'-' {
            self.pos += 1;
        }
        while self.pos < self.src.len() && self.src[self.pos].is_ascii_digit() {
            self.pos += 1;
        }
        std::str::from_utf8(&self.src[start..self.pos])
            .expect("ASCII digits")
            .parse::<i64>()
            .expect("valid i64")
    }
}

fn load_spec() -> JsonVal {
    let mut path = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
    path.push("../spec/format_vectors.json");
    let raw = std::fs::read_to_string(&path).expect("read format_vectors.json");
    JsonParser::new(&raw).parse_value()
}

type FormatFn = fn(&str) -> bool;

fn validator_dispatch() -> BTreeMap<&'static str, FormatFn> {
    let mut map: BTreeMap<&'static str, FormatFn> = BTreeMap::new();
    map.insert("address", is_address);
    map.insert("email", is_email);
    map.insert("host_and_port_optional", |s| is_host_and_port(s, false));
    map.insert("host_and_port_required", |s| is_host_and_port(s, true));
    map.insert("hostname", is_hostname);
    map.insert("http_header_name_loose", |s| is_http_header_name(s, false));
    map.insert("http_header_name_strict", |s| is_http_header_name(s, true));
    map.insert("http_header_value_loose", |s| {
        is_http_header_value(s, false)
    });
    map.insert("http_header_value_strict", |s| {
        is_http_header_value(s, true)
    });
    map.insert("ip", is_ip);
    map.insert("ip_prefix", is_ip_prefix);
    map.insert("ip_with_prefixlen", is_ip_with_prefixlen);
    map.insert("ipv4", is_ipv4);
    map.insert("ipv4_prefix", is_ipv4_prefix);
    map.insert("ipv4_with_prefixlen", is_ipv4_with_prefixlen);
    map.insert("ipv6", is_ipv6);
    map.insert("ipv6_prefix", is_ipv6_prefix);
    map.insert("ipv6_with_prefixlen", is_ipv6_with_prefixlen);
    map.insert("protobuf_dot_fqn", is_protobuf_dot_fqn);
    map.insert("protobuf_fqn", is_protobuf_fqn);
    map.insert("tuuid", is_tuuid);
    map.insert("ulid", is_ulid);
    map.insert("uri", is_uri);
    map.insert("uri_ref", is_uri_ref);
    map.insert("uuid", is_uuid);
    map
}

#[test]
fn format_vectors_json_all_665_pass() {
    let root = load_spec();
    let obj = root.as_object();
    assert_eq!(obj["version"].as_i64(), 1);

    let validators = obj["validators"].as_object();
    let dispatch = validator_dispatch();

    let spec_keys: Vec<&str> = validators.keys().map(String::as_str).collect();
    let dispatch_keys: Vec<&str> = dispatch.keys().copied().collect();
    assert_eq!(spec_keys, dispatch_keys, "validator group keys must match");

    let mut total = 0usize;
    for (name, func) in &dispatch {
        let vectors = validators[*name].as_array();
        assert!(!vectors.is_empty(), "validator {name} must have vectors");
        for (idx, item) in vectors.iter().enumerate() {
            let entry = item.as_object();
            let input = entry["input"].as_str();
            let want = entry["valid"].as_bool();
            let note = entry["note"].as_str();
            let got = func(input);
            assert_eq!(
                got, want,
                "{name}[{idx}] ({input:?}) [{note}]: got {got}, want {want}"
            );
            total += 1;
        }
    }

    let utf8_counts = obj["utf8_counts"].as_array();
    assert!(!utf8_counts.is_empty());
    for (idx, item) in utf8_counts.iter().enumerate() {
        let entry = item.as_object();
        let input = entry["input"].as_str();
        let want_cp = entry["code_points"].as_i64() as u64;
        let want_bytes = entry["bytes"].as_i64() as u64;
        let note = entry["note"].as_str();
        assert_eq!(
            utf8_len(input),
            want_cp,
            "utf8_counts[{idx}] ({input:?}) [{note}] code_points"
        );
        assert_eq!(
            utf8_byte_len(input),
            want_bytes,
            "utf8_counts[{idx}] ({input:?}) [{note}] bytes"
        );
        assert!(is_valid_utf8(input.as_bytes()));
        total += 1;
    }

    assert_eq!(total, 665, "expected exact 665 format & utf8 vectors");
}

#[test]
fn ip_version_and_prefix_helper_parity() {
    let root = load_spec();
    let validators = root.as_object()["validators"].as_object();

    let checks: [(&str, FormatFn); 9] = [
        ("ip", |s| is_ip_version(s, 0)),
        ("ipv4", |s| is_ip_version(s, 4)),
        ("ipv6", |s| is_ip_version(s, 6)),
        ("ip_prefix", |s| is_ip_prefix_check(s, 0, true)),
        ("ipv4_prefix", |s| is_ip_prefix_check(s, 4, true)),
        ("ipv6_prefix", |s| is_ip_prefix_check(s, 6, true)),
        ("ip_with_prefixlen", |s| is_ip_prefix_check(s, 0, false)),
        ("ipv4_with_prefixlen", |s| is_ip_prefix_check(s, 4, false)),
        ("ipv6_with_prefixlen", |s| is_ip_prefix_check(s, 6, false)),
    ];

    for (name, func) in checks {
        for item in validators[name].as_array() {
            let entry = item.as_object();
            let input = entry["input"].as_str();
            let want = entry["valid"].as_bool();
            assert_eq!(func(input), want, "helper {name}({input:?})");
        }
    }
}
