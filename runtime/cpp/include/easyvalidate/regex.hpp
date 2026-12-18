#ifndef EASYVALIDATE_REGEX_HPP_
#define EASYVALIDATE_REGEX_HPP_

#include <algorithm>
#include <array>
#include <cstddef>
#include <cstdint>
#include <string>
#include <string_view>
#include <utility>
#include <vector>

#if !defined(EASYVALIDATE_NO_RE2)
#include <re2/re2.h>
#endif

namespace easyvalidate {

#if !defined(EASYVALIDATE_NO_RE2)

// Native RE2 regex wrapper (default for runtime=package).
// Adapts automatically across RE2 versions using either absl::string_view or re2::StringPiece.
class CompiledRegex {
 private:
  static ::re2::RE2::Options MakeOptions() noexcept {
    ::re2::RE2::Options opts;
    opts.set_log_errors(false);
    return opts;
  }

  static auto MakeArg(std::string_view sv) noexcept {
    if constexpr (requires { ::re2::RE2::PartialMatch(sv, std::declval<const ::re2::RE2&>()); }) {
      return sv;
    } else {
      return ::re2::StringPiece(sv.data(), sv.size());
    }
  }

 public:
  explicit CompiledRegex(std::string_view pattern)
      : re_(MakeArg(pattern), MakeOptions()) {}

  [[nodiscard]] bool ok() const noexcept { return re_.ok(); }

  [[nodiscard]] bool Match(std::string_view input) const noexcept {
    if (!re_.ok()) {
      return false;
    }
    return ::re2::RE2::PartialMatch(MakeArg(input), re_);
  }

 private:
  ::re2::RE2 re_;
};

#else  // defined(EASYVALIDATE_NO_RE2)

namespace detail::nfa {

inline constexpr std::uint32_t kMaxCodePoint = 0x10FFFFu;
inline constexpr std::uint32_t kNoCodePoint = 0xFFFFFFFFu;
inline constexpr std::size_t kStackNfaCap = 256;
inline constexpr std::uint32_t kMaxRepeatExpand = 1000;

struct CodeRange {
  std::uint32_t lo = 0;
  std::uint32_t hi = 0;
};

struct CharClass {
  std::vector<CodeRange> ranges;
  bool negated = false;

  void AddRange(std::uint32_t lo, std::uint32_t hi) {
    if (lo <= hi) {
      ranges.push_back(CodeRange{lo, hi});
    }
  }

  void AddSingle(std::uint32_t cp) { ranges.push_back(CodeRange{cp, cp}); }

  void FoldAsciiCase() {
    const std::size_t orig = ranges.size();
    for (std::size_t i = 0; i < orig; ++i) {
      const auto r = ranges[i];
      if (r.lo <= 'z' && r.hi >= 'a') {
        const std::uint32_t lo = std::max<std::uint32_t>(r.lo, 'a');
        const std::uint32_t hi = std::min<std::uint32_t>(r.hi, 'z');
        ranges.push_back(CodeRange{lo - ('a' - 'A'), hi - ('a' - 'A')});
      }
      if (r.lo <= 'Z' && r.hi >= 'A') {
        const std::uint32_t lo = std::max<std::uint32_t>(r.lo, 'A');
        const std::uint32_t hi = std::min<std::uint32_t>(r.hi, 'Z');
        ranges.push_back(CodeRange{lo + ('a' - 'A'), hi + ('a' - 'A')});
      }
    }
  }

  void Normalize() {
    if (ranges.empty()) return;
    std::sort(ranges.begin(), ranges.end(), [](const CodeRange& a, const CodeRange& b) {
      return a.lo < b.lo || (a.lo == b.lo && a.hi < b.hi);
    });
    std::size_t out = 0;
    for (std::size_t i = 1; i < ranges.size(); ++i) {
      if (ranges[i].lo <= ranges[out].hi + 1u) {
        if (ranges[i].hi > ranges[out].hi) {
          ranges[out].hi = ranges[i].hi;
        }
      } else {
        ranges[++out] = ranges[i];
      }
    }
    ranges.resize(out + 1);
  }

  [[nodiscard]] bool Matches(std::uint32_t cp) const noexcept {
    bool hit = false;
    std::size_t lo = 0;
    std::size_t hi = ranges.size();
    while (lo < hi) {
      const std::size_t mid = lo + (hi - lo) / 2;
      if (cp < ranges[mid].lo) {
        hi = mid;
      } else if (cp > ranges[mid].hi) {
        lo = mid + 1;
      } else {
        hit = true;
        break;
      }
    }
    return negated ? !hit : hit;
  }
};

enum AssertFlag : std::uint8_t {
  kAssertBeginText = 1u << 0,
  kAssertEndText = 1u << 1,
  kAssertBeginLine = 1u << 2,
  kAssertEndLine = 1u << 3,
  kAssertWordBoundary = 1u << 4,
  kAssertNonWordBoundary = 1u << 5,
};

struct Flags {
  bool ignore_case = false;
  bool dot_all = false;
  bool multiline = false;
  bool ungreedy = false;
};

struct DecodeCP {
  std::uint32_t cp = 0;
  std::size_t len = 1;
};

inline DecodeCP DecodeUTF8(std::string_view s, std::size_t pos) noexcept {
  const std::size_t rem = s.size() - pos;
  const auto b0 = static_cast<unsigned char>(s[pos]);
  if (b0 < 0x80) return DecodeCP{b0, 1};
  if (b0 >= 0xC2 && b0 < 0xE0 && rem >= 2) {
    const auto b1 = static_cast<unsigned char>(s[pos + 1]);
    if ((b1 & 0xC0) == 0x80) {
      return DecodeCP{(static_cast<std::uint32_t>(b0 & 0x1F) << 6) | (b1 & 0x3F), 2};
    }
  } else if (b0 >= 0xE0 && b0 < 0xF0 && rem >= 3) {
    const auto b1 = static_cast<unsigned char>(s[pos + 1]);
    const auto b2 = static_cast<unsigned char>(s[pos + 2]);
    if ((b1 & 0xC0) == 0x80 && (b2 & 0xC0) == 0x80) {
      return DecodeCP{(static_cast<std::uint32_t>(b0 & 0x0F) << 12) |
                          (static_cast<std::uint32_t>(b1 & 0x3F) << 6) | (b2 & 0x3F),
                      3};
    }
  } else if (b0 >= 0xF0 && b0 <= 0xF4 && rem >= 4) {
    const auto b1 = static_cast<unsigned char>(s[pos + 1]);
    const auto b2 = static_cast<unsigned char>(s[pos + 2]);
    const auto b3 = static_cast<unsigned char>(s[pos + 3]);
    if ((b1 & 0xC0) == 0x80 && (b2 & 0xC0) == 0x80 && (b3 & 0xC0) == 0x80) {
      return DecodeCP{(static_cast<std::uint32_t>(b0 & 0x07) << 18) |
                          (static_cast<std::uint32_t>(b1 & 0x3F) << 12) |
                          (static_cast<std::uint32_t>(b2 & 0x3F) << 6) | (b3 & 0x3F),
                      4};
    }
  }
  return DecodeCP{0xFFFDu, 1};
}

inline constexpr bool IsWordCP(std::uint32_t cp) noexcept {
  return (cp >= '0' && cp <= '9') || (cp >= 'A' && cp <= 'Z') ||
         (cp >= 'a' && cp <= 'z') || cp == '_';
}

inline constexpr std::uint32_t AsciiLower(std::uint32_t cp) noexcept {
  return (cp >= 'A' && cp <= 'Z') ? (cp + ('a' - 'A')) : cp;
}

inline void AddShorthandClass(CharClass& cc, char ch, bool negate_class) {
  auto add_complement = [&](const CharClass& base) {
    CharClass tmp = base;
    tmp.Normalize();
    std::uint32_t cur = 0;
    for (const auto& r : tmp.ranges) {
      if (cur < r.lo) cc.AddRange(cur, r.lo - 1u);
      if (r.hi >= kMaxCodePoint) {
        cur = kMaxCodePoint + 1u;
        break;
      }
      cur = r.hi + 1u;
    }
    if (cur <= kMaxCodePoint) cc.AddRange(cur, kMaxCodePoint);
  };

  CharClass base;
  switch (ch) {
    case 'd':
    case 'D':
      base.AddRange('0', '9');
      if ((ch == 'D') != negate_class) {
        add_complement(base);
      } else {
        for (const auto& r : base.ranges) cc.ranges.push_back(r);
      }
      return;
    case 'w':
    case 'W':
      base.AddRange('0', '9');
      base.AddRange('A', 'Z');
      base.AddSingle('_');
      base.AddRange('a', 'z');
      if ((ch == 'W') != negate_class) {
        add_complement(base);
      } else {
        for (const auto& r : base.ranges) cc.ranges.push_back(r);
      }
      return;
    case 's':
    case 'S':
      base.AddSingle('\t');
      base.AddSingle('\n');
      base.AddSingle('\f');
      base.AddSingle('\r');
      base.AddSingle(' ');
      if ((ch == 'S') != negate_class) {
        add_complement(base);
      } else {
        for (const auto& r : base.ranges) cc.ranges.push_back(r);
      }
      return;
    default:
      return;
  }
}

inline bool AddPosixClass(CharClass& cc, std::string_view name) {
  bool neg = false;
  if (name.starts_with("^")) {
    neg = true;
    name.remove_prefix(1);
  }
  CharClass base;
  if (name == "alnum") {
    base.AddRange('0', '9');
    base.AddRange('A', 'Z');
    base.AddRange('a', 'z');
  } else if (name == "alpha") {
    base.AddRange('A', 'Z');
    base.AddRange('a', 'z');
  } else if (name == "ascii") {
    base.AddRange(0x00, 0x7F);
  } else if (name == "blank") {
    base.AddSingle('\t');
    base.AddSingle(' ');
  } else if (name == "cntrl") {
    base.AddRange(0x00, 0x1F);
    base.AddSingle(0x7F);
  } else if (name == "digit") {
    base.AddRange('0', '9');
  } else if (name == "graph") {
    base.AddRange(0x21, 0x7E);
  } else if (name == "lower") {
    base.AddRange('a', 'z');
  } else if (name == "print") {
    base.AddRange(0x20, 0x7E);
  } else if (name == "punct") {
    base.AddRange(0x21, 0x2F);
    base.AddRange(0x3A, 0x40);
    base.AddRange(0x5B, 0x60);
    base.AddRange(0x7B, 0x7E);
  } else if (name == "space") {
    base.AddRange(0x09, 0x0D);
    base.AddSingle(0x20);
  } else if (name == "upper") {
    base.AddRange('A', 'Z');
  } else if (name == "word") {
    base.AddRange('0', '9');
    base.AddRange('A', 'Z');
    base.AddSingle('_');
    base.AddRange('a', 'z');
  } else if (name == "xdigit") {
    base.AddRange('0', '9');
    base.AddRange('A', 'F');
    base.AddRange('a', 'f');
  } else {
    return false;
  }
  if (!neg) {
    for (const auto& r : base.ranges) cc.ranges.push_back(r);
    return true;
  }
  base.Normalize();
  std::uint32_t cur = 0;
  for (const auto& r : base.ranges) {
    if (cur < r.lo) cc.AddRange(cur, r.lo - 1u);
    if (r.hi >= kMaxCodePoint) {
      cur = kMaxCodePoint + 1u;
      break;
    }
    cur = r.hi + 1u;
  }
  if (cur <= kMaxCodePoint) cc.AddRange(cur, kMaxCodePoint);
  return true;
}

inline bool AddUnicodeProperty(CharClass& cc, std::string_view name, bool neg) {
  CharClass base;
  if (name == "ASCII") {
    base.AddRange(0x00, 0x7F);
  } else if (name == "L" || name == "Letter") {
    base.AddRange('A', 'Z');
    base.AddRange('a', 'z');
    base.AddRange(0x00C0, 0x00D6);
    base.AddRange(0x00D8, 0x00F6);
    base.AddRange(0x00F8, 0x02FF);
    base.AddRange(0x0370, 0x037D);
    base.AddRange(0x037F, 0x1FFF);
    base.AddRange(0x2C00, 0x2FEF);
    base.AddRange(0x3041, 0xD7AF);
    base.AddRange(0xF900, 0xFDCF);
    base.AddRange(0xFDF0, 0xFFFD);
  } else if (name == "Lu") {
    base.AddRange('A', 'Z');
    base.AddRange(0x00C0, 0x00D6);
    base.AddRange(0x00D8, 0x00DE);
    base.AddRange(0x0410, 0x042F);
  } else if (name == "Ll") {
    base.AddRange('a', 'z');
    base.AddRange(0x00DF, 0x00F6);
    base.AddRange(0x00F8, 0x00FF);
    base.AddRange(0x0430, 0x044F);
  } else if (name == "N" || name == "Nd" || name == "Number") {
    base.AddRange('0', '9');
  } else if (name == "Z" || name == "Zs") {
    base.AddSingle(0x20);
    base.AddSingle(0xA0);
    base.AddSingle(0x1680);
    base.AddRange(0x2000, 0x200A);
    base.AddSingle(0x202F);
    base.AddSingle(0x205F);
    base.AddSingle(0x3000);
  } else if (name == "P" || name == "Punctuation") {
    base.AddRange(0x21, 0x23);
    base.AddRange(0x25, 0x2A);
    base.AddRange(0x2C, 0x2F);
    base.AddRange(0x3A, 0x3B);
    base.AddRange(0x3F, 0x40);
    base.AddRange(0x5B, 0x5D);
    base.AddSingle(0x5F);
    base.AddSingle(0x7B);
    base.AddSingle(0x7D);
  } else if (name == "S" || name == "Symbol") {
    base.AddSingle(0x24);
    base.AddSingle(0x2B);
    base.AddRange(0x3C, 0x3E);
    base.AddSingle(0x5E);
    base.AddSingle(0x60);
    base.AddSingle(0x7C);
    base.AddSingle(0x7E);
  } else if (name == "C" || name == "Cc") {
    base.AddRange(0x00, 0x1F);
    base.AddRange(0x7F, 0x9F);
  } else if (name == "Latin") {
    base.AddRange('A', 'Z');
    base.AddRange('a', 'z');
    base.AddRange(0x00C0, 0x00D6);
    base.AddRange(0x00D8, 0x00F6);
    base.AddRange(0x00F8, 0x024F);
  } else {
    return false;
  }
  if (!neg) {
    for (const auto& r : base.ranges) cc.ranges.push_back(r);
    return true;
  }
  base.Normalize();
  std::uint32_t cur = 0;
  for (const auto& r : base.ranges) {
    if (cur < r.lo) cc.AddRange(cur, r.lo - 1u);
    if (r.hi >= kMaxCodePoint) {
      cur = kMaxCodePoint + 1u;
      break;
    }
    cur = r.hi + 1u;
  }
  if (cur <= kMaxCodePoint) cc.AddRange(cur, kMaxCodePoint);
  return true;
}

enum class NodeKind : std::uint8_t {
  kEmpty,
  kChar,
  kCharCI,
  kClass,
  kAny,
  kAnyNL,
  kAssert,
  kConcat,
  kAlt,
  kRepeat,
};

struct Node {
  NodeKind kind = NodeKind::kEmpty;
  std::uint32_t cp = 0;
  std::uint32_t class_idx = 0;
  std::uint8_t assert_flag = 0;
  std::uint32_t min_rep = 0;
  std::uint32_t max_rep = 0;  // kMaxCodePoint == unbounded
  std::vector<std::uint32_t> children;
};

enum class InstOp : std::uint8_t {
  kMatch,
  kChar,
  kCharCI,
  kClass,
  kAny,
  kAnyNL,
  kAssert,
  kJmp,
  kSplit,
};

struct Inst {
  InstOp op = InstOp::kMatch;
  std::uint32_t arg = 0;
  std::uint32_t out1 = 0;
  std::uint32_t out2 = 0;
};

class Parser {
 public:
  Parser(std::string_view pat, std::vector<CharClass>& classes)
      : pat_(pat), classes_(classes) {}

  bool Parse(std::vector<Node>& nodes, std::uint32_t& root_idx) {
    nodes_ = &nodes;
    ok_ = true;
    root_idx = ParseAlt();
    if (pos_ != pat_.size()) {
      ok_ = false;
    }
    return ok_;
  }

 private:
  std::uint32_t AddNode(Node n) {
    const auto idx = static_cast<std::uint32_t>(nodes_->size());
    nodes_->push_back(std::move(n));
    return idx;
  }

  static int HexVal(char ch) noexcept {
    if (ch >= '0' && ch <= '9') return ch - '0';
    if (ch >= 'a' && ch <= 'f') return ch - 'a' + 10;
    if (ch >= 'A' && ch <= 'F') return ch - 'A' + 10;
    return -1;
  }

  std::uint32_t ParseAlt() {
    std::vector<std::uint32_t> branches;
    branches.push_back(ParseConcat());
    while (ok_ && pos_ < pat_.size() && pat_[pos_] == '|') {
      ++pos_;
      branches.push_back(ParseConcat());
    }
    if (branches.size() == 1) return branches[0];
    Node n;
    n.kind = NodeKind::kAlt;
    n.children = std::move(branches);
    return AddNode(std::move(n));
  }

  std::uint32_t ParseConcat() {
    const Flags saved = flags_;
    std::vector<std::uint32_t> items;
    while (ok_ && pos_ < pat_.size()) {
      const char ch = pat_[pos_];
      if (ch == ')' || ch == '|') break;
      const std::uint32_t atom = ParseAtom();
      if (!ok_) return 0;
      const std::uint32_t quant = ParseQuantifier(atom);
      if (!ok_) return 0;
      if ((*nodes_)[quant].kind != NodeKind::kEmpty) {
        items.push_back(quant);
      }
    }
    flags_ = saved;
    if (items.empty()) return AddNode(Node{});
    if (items.size() == 1) return items[0];
    Node n;
    n.kind = NodeKind::kConcat;
    n.children = std::move(items);
    return AddNode(std::move(n));
  }

  std::uint32_t ParseAtom() {
    const char ch = pat_[pos_];
    switch (ch) {
      case '(':
        return ParseGroup();
      case '[':
        return ParseCharClass();
      case '\\':
        return ParseEscapeAtom();
      case '.': {
        ++pos_;
        Node n;
        n.kind = flags_.dot_all ? NodeKind::kAnyNL : NodeKind::kAny;
        return AddNode(std::move(n));
      }
      case '^': {
        ++pos_;
        Node n;
        n.kind = NodeKind::kAssert;
        n.assert_flag = flags_.multiline ? kAssertBeginLine : kAssertBeginText;
        return AddNode(std::move(n));
      }
      case '$': {
        ++pos_;
        Node n;
        n.kind = NodeKind::kAssert;
        n.assert_flag = flags_.multiline ? kAssertEndLine : kAssertEndText;
        return AddNode(std::move(n));
      }
      case '*':
      case '+':
      case '?':
        ok_ = false;
        return 0;
      default: {
        const DecodeCP dec = DecodeUTF8(pat_, pos_);
        pos_ += dec.len;
        return MakeCharNode(dec.cp);
      }
    }
  }

  std::uint32_t MakeCharNode(std::uint32_t cp) {
    Node n;
    if (flags_.ignore_case && ((cp >= 'A' && cp <= 'Z') || (cp >= 'a' && cp <= 'z'))) {
      n.kind = NodeKind::kCharCI;
      n.cp = AsciiLower(cp);
    } else {
      n.kind = NodeKind::kChar;
      n.cp = cp;
    }
    return AddNode(std::move(n));
  }

  std::uint32_t ParseGroup() {
    ++pos_;  // consume '('
    if (pos_ >= pat_.size()) {
      ok_ = false;
      return 0;
    }
    if (pat_[pos_] == '?') {
      ++pos_;
      if (pos_ >= pat_.size()) {
        ok_ = false;
        return 0;
      }
      if (pat_[pos_] == ':') {
        ++pos_;
        const std::uint32_t sub = ParseAlt();
        if (!ok_ || pos_ >= pat_.size() || pat_[pos_] != ')') {
          ok_ = false;
          return 0;
        }
        ++pos_;
        return sub;
      }
      if (pat_[pos_] == 'P' && pos_ + 1 < pat_.size() && pat_[pos_ + 1] == '<') {
        pos_ += 2;
        const std::size_t gt = pat_.find('>', pos_);
        if (gt == std::string_view::npos) {
          ok_ = false;
          return 0;
        }
        pos_ = gt + 1;
        const std::uint32_t sub = ParseAlt();
        if (!ok_ || pos_ >= pat_.size() || pat_[pos_] != ')') {
          ok_ = false;
          return 0;
        }
        ++pos_;
        return sub;
      }
      // Inline flags (?imsU-imsU) or (?imsU-imsU:...)
      Flags next = flags_;
      bool enable = true;
      bool saw_flag = false;
      while (pos_ < pat_.size() && pat_[pos_] != ')' && pat_[pos_] != ':') {
        switch (pat_[pos_]) {
          case '-':
            enable = false;
            break;
          case 'i':
            next.ignore_case = enable;
            saw_flag = true;
            break;
          case 's':
            next.dot_all = enable;
            saw_flag = true;
            break;
          case 'm':
            next.multiline = enable;
            saw_flag = true;
            break;
          case 'U':
            next.ungreedy = enable;
            saw_flag = true;
            break;
          default:
            ok_ = false;
            return 0;
        }
        ++pos_;
      }
      if (pos_ >= pat_.size() || (!saw_flag && pat_[pos_] == ')')) {
        ok_ = false;
        return 0;
      }
      if (pat_[pos_] == ')') {
        ++pos_;
        flags_ = next;
        return AddNode(Node{});
      }
      ++pos_;  // consume ':'
      const Flags prev = flags_;
      flags_ = next;
      const std::uint32_t sub = ParseAlt();
      flags_ = prev;
      if (!ok_ || pos_ >= pat_.size() || pat_[pos_] != ')') {
        ok_ = false;
        return 0;
      }
      ++pos_;
      return sub;
    }
    const std::uint32_t sub = ParseAlt();
    if (!ok_ || pos_ >= pat_.size() || pat_[pos_] != ')') {
      ok_ = false;
      return 0;
    }
    ++pos_;
    return sub;
  }

  std::uint32_t ParseEscapeAtom() {
    ++pos_;  // consume '\\'
    if (pos_ >= pat_.size()) {
      ok_ = false;
      return 0;
    }
    const char ch = pat_[pos_];
    switch (ch) {
      case 'A':
        ++pos_;
        return MakeAssert(kAssertBeginText);
      case 'z':
        ++pos_;
        return MakeAssert(kAssertEndText);
      case 'b':
        ++pos_;
        return MakeAssert(kAssertWordBoundary);
      case 'B':
        ++pos_;
        return MakeAssert(kAssertNonWordBoundary);
      case 'd':
      case 'D':
      case 'w':
      case 'W':
      case 's':
      case 'S': {
        ++pos_;
        CharClass cc;
        AddShorthandClass(cc, ch, false);
        cc.Normalize();
        return MakeClassNode(std::move(cc));
      }
      case 'p':
      case 'P': {
        const bool neg = (ch == 'P');
        ++pos_;
        CharClass cc;
        if (!ParseUnicodePropEscape(cc, neg)) {
          ok_ = false;
          return 0;
        }
        cc.Normalize();
        return MakeClassNode(std::move(cc));
      }
      case 'Q': {
        ++pos_;
        std::vector<std::uint32_t> lit_nodes;
        while (pos_ < pat_.size()) {
          if (pat_[pos_] == '\\' && pos_ + 1 < pat_.size() && pat_[pos_ + 1] == 'E') {
            pos_ += 2;
            break;
          }
          const DecodeCP dec = DecodeUTF8(pat_, pos_);
          pos_ += dec.len;
          lit_nodes.push_back(MakeCharNode(dec.cp));
        }
        if (lit_nodes.empty()) return AddNode(Node{});
        if (lit_nodes.size() == 1) return lit_nodes[0];
        Node n;
        n.kind = NodeKind::kConcat;
        n.children = std::move(lit_nodes);
        return AddNode(std::move(n));
      }
      default: {
        std::uint32_t cp = 0;
        if (!ParseEscapeValue(cp)) {
          ok_ = false;
          return 0;
        }
        return MakeCharNode(cp);
      }
    }
  }

  std::uint32_t MakeAssert(std::uint8_t flag) {
    Node n;
    n.kind = NodeKind::kAssert;
    n.assert_flag = flag;
    return AddNode(std::move(n));
  }

  std::uint32_t MakeClassNode(CharClass cc) {
    const auto idx = static_cast<std::uint32_t>(classes_.size());
    classes_.push_back(std::move(cc));
    Node n;
    n.kind = NodeKind::kClass;
    n.class_idx = idx;
    return AddNode(std::move(n));
  }

  bool ParseUnicodePropEscape(CharClass& cc, bool neg) {
    if (pos_ >= pat_.size()) return false;
    std::string_view name;
    if (pat_[pos_] == '{') {
      ++pos_;
      const std::size_t close = pat_.find('}', pos_);
      if (close == std::string_view::npos) return false;
      name = pat_.substr(pos_, close - pos_);
      pos_ = close + 1;
      if (name.starts_with("^")) {
        neg = !neg;
        name.remove_prefix(1);
      }
    } else {
      name = pat_.substr(pos_, 1);
      ++pos_;
    }
    return AddUnicodeProperty(cc, name, neg);
  }

  bool ParseEscapeValue(std::uint32_t& out) {
    if (pos_ >= pat_.size()) return false;
    const char ch = pat_[pos_];
    switch (ch) {
      case 'a':
        ++pos_;
        out = '\a';
        return true;
      case 'f':
        ++pos_;
        out = '\f';
        return true;
      case 'n':
        ++pos_;
        out = '\n';
        return true;
      case 'r':
        ++pos_;
        out = '\r';
        return true;
      case 't':
        ++pos_;
        out = '\t';
        return true;
      case 'v':
        ++pos_;
        out = '\v';
        return true;
      case 'x': {
        ++pos_;
        if (pos_ < pat_.size() && pat_[pos_] == '{') {
          ++pos_;
          std::uint32_t val = 0;
          std::size_t digits = 0;
          while (pos_ < pat_.size() && pat_[pos_] != '}') {
            const int d = HexVal(pat_[pos_++]);
            if (d < 0) return false;
            val = (val << 4) | static_cast<std::uint32_t>(d);
            ++digits;
            if (val > kMaxCodePoint) return false;
          }
          if (digits == 0 || pos_ >= pat_.size() || pat_[pos_] != '}') return false;
          ++pos_;
          out = val;
          return true;
        }
        if (pos_ + 1 >= pat_.size()) return false;
        const int h1 = HexVal(pat_[pos_]);
        const int h2 = HexVal(pat_[pos_ + 1]);
        if (h1 < 0 || h2 < 0) return false;
        pos_ += 2;
        out = static_cast<std::uint32_t>((h1 << 4) | h2);
        return true;
      }
      case '0':
      case '1':
      case '2':
      case '3':
      case '4':
      case '5':
      case '6':
      case '7': {
        std::uint32_t val = 0;
        for (int i = 0; i < 3 && pos_ < pat_.size() && pat_[pos_] >= '0' && pat_[pos_] <= '7'; ++i) {
          val = (val << 3) | static_cast<std::uint32_t>(pat_[pos_++] - '0');
        }
        out = val;
        return true;
      }
      default: {
        const DecodeCP dec = DecodeUTF8(pat_, pos_);
        pos_ += dec.len;
        out = dec.cp;
        return true;
      }
    }
  }

  std::uint32_t ParseCharClass() {
    ++pos_;  // consume '['
    CharClass cc;
    if (pos_ < pat_.size() && pat_[pos_] == '^') {
      cc.negated = true;
      ++pos_;
    }
    bool first = true;
    while (ok_ && pos_ < pat_.size()) {
      if (pat_[pos_] == ']' && !first) {
        ++pos_;
        if (flags_.ignore_case) {
          cc.FoldAsciiCase();
        }
        cc.Normalize();
        return MakeClassNode(std::move(cc));
      }
      first = false;
      // POSIX class [:name:]
      if (pat_[pos_] == '[' && pos_ + 1 < pat_.size() && pat_[pos_ + 1] == ':') {
        const std::size_t end_posix = pat_.find(":]", pos_ + 2);
        if (end_posix != std::string_view::npos) {
          const std::string_view pname = pat_.substr(pos_ + 2, end_posix - (pos_ + 2));
          if (!AddPosixClass(cc, pname)) {
            ok_ = false;
            return 0;
          }
          pos_ = end_posix + 2;
          continue;
        }
      }
      // Escape inside class.
      if (pat_[pos_] == '\\' && pos_ + 1 < pat_.size()) {
        const char next = pat_[pos_ + 1];
        if (next == 'd' || next == 'D' || next == 'w' || next == 'W' || next == 's' || next == 'S') {
          pos_ += 2;
          AddShorthandClass(cc, next, false);
          continue;
        }
        if (next == 'p' || next == 'P') {
          pos_ += 2;
          if (!ParseUnicodePropEscape(cc, next == 'P')) {
            ok_ = false;
            return 0;
          }
          continue;
        }
      }
      std::uint32_t lo = 0;
      if (!ParseClassItemCP(lo)) {
        ok_ = false;
        return 0;
      }
      if (pos_ + 1 < pat_.size() && pat_[pos_] == '-' && pat_[pos_ + 1] != ']') {
        ++pos_;  // consume '-'
        std::uint32_t hi = 0;
        if (!ParseClassItemCP(hi) || lo > hi) {
          ok_ = false;
          return 0;
        }
        cc.AddRange(lo, hi);
      } else {
        cc.AddSingle(lo);
      }
    }
    ok_ = false;
    return 0;
  }

  bool ParseClassItemCP(std::uint32_t& out) {
    if (pos_ >= pat_.size()) return false;
    if (pat_[pos_] == '\\') {
      ++pos_;
      return ParseEscapeValue(out);
    }
    const DecodeCP dec = DecodeUTF8(pat_, pos_);
    pos_ += dec.len;
    out = dec.cp;
    return true;
  }

  std::uint32_t ParseQuantifier(std::uint32_t atom) {
    if (pos_ >= pat_.size()) return atom;
    std::uint32_t min_r = 0;
    std::uint32_t max_r = 0;
    const char ch = pat_[pos_];
    if (ch == '*') {
      ++pos_;
      min_r = 0;
      max_r = kMaxCodePoint;
    } else if (ch == '+') {
      ++pos_;
      min_r = 1;
      max_r = kMaxCodePoint;
    } else if (ch == '?') {
      ++pos_;
      min_r = 0;
      max_r = 1;
    } else if (ch == '{') {
      const std::size_t saved = pos_;
      ++pos_;
      if (!ParseDecimal(min_r)) {
        pos_ = saved;
        return atom;
      }
      if (pos_ < pat_.size() && pat_[pos_] == '}') {
        ++pos_;
        max_r = min_r;
      } else if (pos_ < pat_.size() && pat_[pos_] == ',') {
        ++pos_;
        if (pos_ < pat_.size() && pat_[pos_] == '}') {
          ++pos_;
          max_r = kMaxCodePoint;
        } else if (ParseDecimal(max_r) && pos_ < pat_.size() && pat_[pos_] == '}') {
          ++pos_;
          if (max_r < min_r) {
            ok_ = false;
            return 0;
          }
        } else {
          pos_ = saved;
          return atom;
        }
      } else {
        pos_ = saved;
        return atom;
      }
    } else {
      return atom;
    }
    if (pos_ < pat_.size() && pat_[pos_] == '?') {
      ++pos_;  // non-greedy modifier does not alter boolean match existence
    }
    if (min_r > kMaxRepeatExpand || (max_r != kMaxCodePoint && max_r > kMaxRepeatExpand)) {
      ok_ = false;
      return 0;
    }
    Node n;
    n.kind = NodeKind::kRepeat;
    n.min_rep = min_r;
    n.max_rep = max_r;
    n.children.push_back(atom);
    return AddNode(std::move(n));
  }

  bool ParseDecimal(std::uint32_t& out) {
    const std::size_t start = pos_;
    std::uint32_t val = 0;
    while (pos_ < pat_.size() && pat_[pos_] >= '0' && pat_[pos_] <= '9') {
      val = val * 10u + static_cast<std::uint32_t>(pat_[pos_++] - '0');
      if (val > kMaxRepeatExpand + 1u) return false;
    }
    if (pos_ == start) return false;
    out = val;
    return true;
  }

  std::string_view pat_;
  std::size_t pos_ = 0;
  Flags flags_{};
  std::vector<CharClass>& classes_;
  std::vector<Node>* nodes_ = nullptr;
  bool ok_ = true;
};

struct Frag {
  std::uint32_t start = 0;
  std::vector<std::uint32_t> outs;  // encoded as (inst_idx << 1) | slot
};

inline void Patch(std::vector<Inst>& insts, const std::vector<std::uint32_t>& outs, std::uint32_t target) {
  for (std::uint32_t enc : outs) {
    const std::uint32_t idx = enc >> 1;
    if ((enc & 1u) == 0u) {
      insts[idx].out1 = target;
    } else {
      insts[idx].out2 = target;
    }
  }
}

inline Frag CompileNode(const std::vector<Node>& nodes, std::uint32_t idx, std::vector<Inst>& insts) {
  const Node& n = nodes[idx];
  switch (n.kind) {
    case NodeKind::kEmpty: {
      const auto pos = static_cast<std::uint32_t>(insts.size());
      insts.push_back(Inst{InstOp::kJmp, 0, 0, 0});
      return Frag{pos, {pos << 1}};
    }
    case NodeKind::kChar: {
      const auto pos = static_cast<std::uint32_t>(insts.size());
      insts.push_back(Inst{InstOp::kChar, n.cp, 0, 0});
      return Frag{pos, {pos << 1}};
    }
    case NodeKind::kCharCI: {
      const auto pos = static_cast<std::uint32_t>(insts.size());
      insts.push_back(Inst{InstOp::kCharCI, n.cp, 0, 0});
      return Frag{pos, {pos << 1}};
    }
    case NodeKind::kClass: {
      const auto pos = static_cast<std::uint32_t>(insts.size());
      insts.push_back(Inst{InstOp::kClass, n.class_idx, 0, 0});
      return Frag{pos, {pos << 1}};
    }
    case NodeKind::kAny: {
      const auto pos = static_cast<std::uint32_t>(insts.size());
      insts.push_back(Inst{InstOp::kAny, 0, 0, 0});
      return Frag{pos, {pos << 1}};
    }
    case NodeKind::kAnyNL: {
      const auto pos = static_cast<std::uint32_t>(insts.size());
      insts.push_back(Inst{InstOp::kAnyNL, 0, 0, 0});
      return Frag{pos, {pos << 1}};
    }
    case NodeKind::kAssert: {
      const auto pos = static_cast<std::uint32_t>(insts.size());
      insts.push_back(Inst{InstOp::kAssert, n.assert_flag, 0, 0});
      return Frag{pos, {pos << 1}};
    }
    case NodeKind::kConcat: {
      Frag cur = CompileNode(nodes, n.children[0], insts);
      for (std::size_t i = 1; i < n.children.size(); ++i) {
        Frag nxt = CompileNode(nodes, n.children[i], insts);
        Patch(insts, cur.outs, nxt.start);
        cur.outs = std::move(nxt.outs);
      }
      return cur;
    }
    case NodeKind::kAlt: {
      Frag cur = CompileNode(nodes, n.children[0], insts);
      for (std::size_t i = 1; i < n.children.size(); ++i) {
        Frag rhs = CompileNode(nodes, n.children[i], insts);
        const auto sp = static_cast<std::uint32_t>(insts.size());
        insts.push_back(Inst{InstOp::kSplit, 0, cur.start, rhs.start});
        cur.start = sp;
        cur.outs.insert(cur.outs.end(), rhs.outs.begin(), rhs.outs.end());
      }
      return cur;
    }
    case NodeKind::kRepeat: {
      const std::uint32_t child = n.children[0];
      std::vector<Frag> seq;
      for (std::uint32_t i = 0; i < n.min_rep; ++i) {
        seq.push_back(CompileNode(nodes, child, insts));
      }
      if (n.max_rep == kMaxCodePoint) {
        // Tail loop: e*
        Frag body = CompileNode(nodes, child, insts);
        const auto sp = static_cast<std::uint32_t>(insts.size());
        insts.push_back(Inst{InstOp::kSplit, 0, body.start, 0});
        Patch(insts, body.outs, sp);
        seq.push_back(Frag{sp, {(sp << 1) | 1u}});
      } else {
        // Optional copies: (max - min) times e?
        for (std::uint32_t i = n.min_rep; i < n.max_rep; ++i) {
          Frag opt = CompileNode(nodes, child, insts);
          const auto sp = static_cast<std::uint32_t>(insts.size());
          insts.push_back(Inst{InstOp::kSplit, 0, opt.start, 0});
          opt.outs.push_back((sp << 1) | 1u);
          seq.push_back(Frag{sp, std::move(opt.outs)});
        }
      }
      if (seq.empty()) {
        const auto pos = static_cast<std::uint32_t>(insts.size());
        insts.push_back(Inst{InstOp::kJmp, 0, 0, 0});
        return Frag{pos, {pos << 1}};
      }
      Frag res = std::move(seq[0]);
      for (std::size_t i = 1; i < seq.size(); ++i) {
        Patch(insts, res.outs, seq[i].start);
        res.outs = std::move(seq[i].outs);
      }
      return res;
    }
  }
  const auto pos = static_cast<std::uint32_t>(insts.size());
  insts.push_back(Inst{InstOp::kJmp, 0, 0, 0});
  return Frag{pos, {pos << 1}};
}

inline bool CheckAssert(std::uint8_t flag,
                        bool at_start,
                        bool at_end,
                        std::uint32_t prev_cp,
                        std::uint32_t next_cp) noexcept {
  switch (flag) {
    case kAssertBeginText:
      return at_start;
    case kAssertEndText:
      return at_end;
    case kAssertBeginLine:
      return at_start || prev_cp == '\n';
    case kAssertEndLine:
      return at_end || next_cp == '\n';
    case kAssertWordBoundary:
      return IsWordCP(prev_cp) != IsWordCP(next_cp);
    case kAssertNonWordBoundary:
      return IsWordCP(prev_cp) == IsWordCP(next_cp);
    default:
      return false;
  }
}

}  // namespace detail::nfa

// Self-contained C++20 Thompson NFA engine (O(N*M) linear-time, zero-alloc match
// for <= 256 states, compatible with -fno-exceptions -fno-rtti) used when
// EASYVALIDATE_NO_RE2 is defined (zero external RE2 dependency for runtime=inline).
class CompiledRegex {
 public:
  explicit CompiledRegex(std::string_view pattern) {
    std::vector<detail::nfa::Node> nodes;
    std::uint32_t root = 0;
    detail::nfa::Parser parser(pattern, classes_);
    if (!parser.Parse(nodes, root)) {
      ok_ = false;
      return;
    }
    detail::nfa::Frag frag = detail::nfa::CompileNode(nodes, root, insts_);
    const auto match_idx = static_cast<std::uint32_t>(insts_.size());
    insts_.push_back(detail::nfa::Inst{detail::nfa::InstOp::kMatch, 0, 0, 0});
    detail::nfa::Patch(insts_, frag.outs, match_idx);
    start_ = frag.start;
    anchored_start_ = (insts_[start_].op == detail::nfa::InstOp::kAssert &&
                       insts_[start_].arg == detail::nfa::kAssertBeginText);
    ok_ = true;
  }

  [[nodiscard]] bool ok() const noexcept { return ok_; }

  [[nodiscard]] bool Match(std::string_view input) const noexcept {
    if (!ok_ || insts_.empty()) return false;
    if (insts_.size() <= detail::nfa::kStackNfaCap) {
      std::array<std::uint32_t, detail::nfa::kStackNfaCap> visited{};
      std::array<std::uint32_t, detail::nfa::kStackNfaCap> curr{};
      std::array<std::uint32_t, detail::nfa::kStackNfaCap> next{};
      std::array<std::uint32_t, detail::nfa::kStackNfaCap> work{};
      return RunNfa(input, visited.data(), curr.data(), next.data(), work.data());
    }
    const std::size_t n = insts_.size();
    std::vector<std::uint32_t> visited(n, 0);
    std::vector<std::uint32_t> curr(n, 0);
    std::vector<std::uint32_t> next(n, 0);
    std::vector<std::uint32_t> work(n, 0);
    return RunNfa(input, visited.data(), curr.data(), next.data(), work.data());
  }

 private:
  bool AddClosure(std::uint32_t seed,
                  std::uint32_t gen,
                  bool at_start,
                  bool at_end,
                  std::uint32_t prev_cp,
                  std::uint32_t next_cp,
                  std::uint32_t* visited,
                  std::uint32_t* dst,
                  std::size_t& dst_len,
                  std::uint32_t* work) const noexcept {
    std::size_t wlen = 0;
    if (visited[seed] != gen) {
      visited[seed] = gen;
      work[wlen++] = seed;
    }
    auto push = [&](std::uint32_t target) noexcept {
      if (visited[target] != gen) {
        visited[target] = gen;
        work[wlen++] = target;
      }
    };
    while (wlen > 0) {
      const std::uint32_t pc = work[--wlen];
      const auto& inst = insts_[pc];
      switch (inst.op) {
        case detail::nfa::InstOp::kMatch:
          return true;
        case detail::nfa::InstOp::kJmp:
          push(inst.out1);
          break;
        case detail::nfa::InstOp::kSplit:
          push(inst.out2);
          push(inst.out1);
          break;
        case detail::nfa::InstOp::kAssert:
          if (detail::nfa::CheckAssert(static_cast<std::uint8_t>(inst.arg),
                                       at_start, at_end, prev_cp, next_cp)) {
            push(inst.out1);
          }
          break;
        case detail::nfa::InstOp::kChar:
        case detail::nfa::InstOp::kCharCI:
        case detail::nfa::InstOp::kClass:
        case detail::nfa::InstOp::kAny:
        case detail::nfa::InstOp::kAnyNL:
          dst[dst_len++] = pc;
          break;
      }
    }
    return false;
  }

  bool RunNfa(std::string_view input,
              std::uint32_t* visited,
              std::uint32_t* curr,
              std::uint32_t* next,
              std::uint32_t* work) const noexcept {
    std::uint32_t gen = 1;
    std::size_t curr_len = 0;
    std::size_t pos = 0;
    std::uint32_t prev_cp = detail::nfa::kNoCodePoint;

    while (true) {
      const bool at_start = (pos == 0);
      const bool at_end = (pos == input.size());
      detail::nfa::DecodeCP dec{detail::nfa::kNoCodePoint, 0};
      if (!at_end) {
        dec = detail::nfa::DecodeUTF8(input, pos);
      }
      if (at_start || !anchored_start_) {
        if (AddClosure(start_, gen, at_start, at_end, prev_cp, dec.cp, visited, curr, curr_len, work)) {
          return true;
        }
      }
      if (at_end) {
        return false;
      }
      if (curr_len == 0 && anchored_start_) {
        return false;
      }

      const std::size_t next_pos = pos + dec.len;
      const bool next_at_end = (next_pos == input.size());
      const std::uint32_t after_cp =
          next_at_end ? detail::nfa::kNoCodePoint : detail::nfa::DecodeUTF8(input, next_pos).cp;

      ++gen;
      if (gen == 0) {
        std::fill_n(visited, insts_.size(), 0u);
        gen = 1;
      }
      std::size_t next_len = 0;
      for (std::size_t i = 0; i < curr_len; ++i) {
        const auto& inst = insts_[curr[i]];
        bool matched = false;
        switch (inst.op) {
          case detail::nfa::InstOp::kChar:
            matched = (dec.cp == inst.arg);
            break;
          case detail::nfa::InstOp::kCharCI:
            matched = (detail::nfa::AsciiLower(dec.cp) == inst.arg);
            break;
          case detail::nfa::InstOp::kClass:
            matched = classes_[inst.arg].Matches(dec.cp);
            break;
          case detail::nfa::InstOp::kAny:
            matched = (dec.cp != '\n');
            break;
          case detail::nfa::InstOp::kAnyNL:
            matched = true;
            break;
          default:
            break;
        }
        if (matched) {
          if (AddClosure(inst.out1, gen, false, next_at_end, dec.cp, after_cp,
                         visited, next, next_len, work)) {
            return true;
          }
        }
      }
      std::swap(curr, next);
      curr_len = next_len;
      prev_cp = dec.cp;
      pos = next_pos;
    }
  }

  std::vector<detail::nfa::Inst> insts_;
  std::vector<detail::nfa::CharClass> classes_;
  std::uint32_t start_ = 0;
  bool anchored_start_ = false;
  bool ok_ = false;
};

#endif  // !defined(EASYVALIDATE_NO_RE2)

}  // namespace easyvalidate

#endif  // EASYVALIDATE_REGEX_HPP_
