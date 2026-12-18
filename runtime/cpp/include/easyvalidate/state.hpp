#ifndef EASYVALIDATE_STATE_HPP_
#define EASYVALIDATE_STATE_HPP_

#include <array>
#include <chrono>
#include <cstddef>
#include <cstdint>
#include <optional>
#include <span>
#include <string>
#include <string_view>
#include <utility>
#include <vector>

#include "easyvalidate/error.hpp"
#include "easyvalidate/options.hpp"

namespace easyvalidate {

// Non-owning, zero-allocation type-erased view over any random-access container
// of strings (std::vector<std::string>, google::protobuf::RepeatedPtrField<std::string>,
// std::span<const std::string_view>, etc.). Compatible with -fno-exceptions -fno-rtti.
struct StringListView {
  const void* ptr = nullptr;
  std::size_t (*size_fn)(const void*) = nullptr;
  std::string_view (*get_fn)(const void*, std::size_t) = nullptr;

  constexpr StringListView() noexcept = default;

  template <typename Container>
  static StringListView From(const Container& c) noexcept {
    StringListView view;
    view.ptr = &c;
    view.size_fn = [](const void* raw) noexcept -> std::size_t {
      return static_cast<std::size_t>(static_cast<const Container*>(raw)->size());
    };
    view.get_fn = [](const void* raw, std::size_t idx) noexcept -> std::string_view {
      using SizeType = decltype(static_cast<const Container*>(raw)->size());
      const auto& elem = (*static_cast<const Container*>(raw))[static_cast<SizeType>(idx)];
      return std::string_view(elem.data(), elem.size());
    };
    return view;
  }

  [[nodiscard]] bool empty() const noexcept { return ptr == nullptr || size_fn(ptr) == 0; }
  [[nodiscard]] std::size_t size() const noexcept { return ptr == nullptr ? 0 : size_fn(ptr); }
  [[nodiscard]] std::string_view operator[](std::size_t idx) const noexcept { return get_fn(ptr, idx); }
};

// Stack-allocated validation cursor shared across nested message calls so valid
// messages incur zero heap allocations up to nesting depth 8.
class ValidationState {
 public:
  static constexpr std::size_t kInlinePathCap = 8;
  static constexpr std::size_t kInlineSkipCap = 4;

  static ValidationState FailFast() noexcept { return ValidationState(true); }
  static ValidationState CollectAll() noexcept { return ValidationState(false); }

  explicit ValidationState(const ValidateOptions& opts) noexcept
      : fail_fast_(opts.fail_fast),
        include_shadow_(opts.include_shadow),
        field_mask_(opts.field_mask.empty() ? StringListView{} : StringListView::From(opts.field_mask)),
        skipped_fields_(opts.skipped_fields.empty() ? StringListView{} : StringListView::From(opts.skipped_fields)),
        contexts_(opts.contexts.empty() ? StringListView{} : StringListView::From(opts.contexts)),
        now_(opts.now) {}

  [[nodiscard]] bool include_shadow() const noexcept { return include_shadow_; }
  [[nodiscard]] StringListView contexts() const noexcept { return contexts_; }
  [[nodiscard]] StringListView field_mask() const noexcept { return field_mask_; }

  void SetFieldMask(StringListView mask) noexcept { field_mask_ = mask; }

  // RAII scope guard for message-level field_mask_field without heap allocations.
  class FieldMaskScope {
   public:
    FieldMaskScope(ValidationState& st, StringListView mask) noexcept
        : st_(st), prev_(st.field_mask()), active_(st.field_mask().empty() && !mask.empty()) {
      if (active_) {
        st_.SetFieldMask(mask);
      }
    }
    ~FieldMaskScope() noexcept {
      if (active_) {
        st_.SetFieldMask(prev_);
      }
    }
    FieldMaskScope(const FieldMaskScope&) = delete;
    FieldMaskScope& operator=(const FieldMaskScope&) = delete;

   private:
    ValidationState& st_;
    StringListView prev_;
    bool active_;
  };

  // Returns a consistent UTC NanoTime for the duration of one validation call.
  [[nodiscard]] NanoTime Now() noexcept {
    if (!now_.has_value()) {
      now_ = TimePointToNanoTime(std::chrono::system_clock::now());
    }
    return *now_;
  }

  // Pushes a field segment onto the inline stack path buffer (0 allocs for depth <= 8).
  void PushField(std::int32_t field_number,
                 std::string_view field_name,
                 std::int32_t field_type = 0,
                 std::int32_t key_type = 0,
                 std::int32_t value_type = 0) {
    PathSlot slot{};
    slot.field_number = field_number;
    slot.field_name = field_name;
    slot.field_type = field_type;
    slot.key_type = key_type;
    slot.value_type = value_type;
    if (path_len_ < kInlinePathCap) {
      path_buf_[path_len_] = slot;
    } else {
      path_overflow_.push_back(slot);
    }
    ++path_len_;
  }

  void SetTopIndex(std::uint64_t idx) noexcept {
    PathSlot& slot = TopSlot();
    slot.subscript_kind = SubscriptKind::kIndex;
    slot.index_val = idx;
  }

  void SetTopStringKey(std::string_view key) noexcept {
    PathSlot& slot = TopSlot();
    slot.subscript_kind = SubscriptKind::kStringKey;
    slot.string_key = key;
  }

  void SetTopIntKey(std::int64_t key) noexcept {
    PathSlot& slot = TopSlot();
    slot.subscript_kind = SubscriptKind::kIntKey;
    slot.int_val = key;
  }

  void SetTopUintKey(std::uint64_t key) noexcept {
    PathSlot& slot = TopSlot();
    slot.subscript_kind = SubscriptKind::kUintKey;
    slot.uint_val = key;
  }

  void SetTopBoolKey(bool key) noexcept {
    PathSlot& slot = TopSlot();
    slot.subscript_kind = SubscriptKind::kBoolKey;
    slot.bool_val = key;
  }

  void ClearTopSubscript() noexcept {
    TopSlot().subscript_kind = SubscriptKind::kNone;
  }

  void PopField() noexcept {
    if (path_len_ == 0) {
      return;
    }
    --path_len_;
    if (path_len_ >= kInlinePathCap) {
      path_overflow_.pop_back();
    }
  }

  // RAII guard for PushField/PopField so early returns always balance the stack.
  class FieldScope {
   public:
    FieldScope(ValidationState& st,
               std::int32_t field_number,
               std::string_view field_name,
               std::int32_t field_type = 0,
               std::int32_t key_type = 0,
               std::int32_t value_type = 0)
        : st_(st) {
      st_.PushField(field_number, field_name, field_type, key_type, value_type);
    }
    ~FieldScope() noexcept { st_.PopField(); }
    FieldScope(const FieldScope&) = delete;
    FieldScope& operator=(const FieldScope&) = delete;

   private:
    ValidationState& st_;
  };

  void PushSkips(std::span<const std::string_view> fields) {
    if (fields.empty()) {
      return;
    }
    SkipScope scope{path_len_, fields};
    if (skip_len_ < kInlineSkipCap) {
      skip_buf_[skip_len_] = scope;
    } else {
      skip_overflow_.push_back(scope);
    }
    ++skip_len_;
  }

  void PopSkips() noexcept {
    if (skip_len_ == 0) {
      return;
    }
    --skip_len_;
    if (skip_len_ >= kInlineSkipCap) {
      skip_overflow_.pop_back();
    }
  }

  class SkipsScope {
   public:
    SkipsScope(ValidationState& st, std::span<const std::string_view> fields)
        : st_(st), pushed_(!fields.empty()) {
      if (pushed_) {
        st_.PushSkips(fields);
      }
    }
    ~SkipsScope() noexcept {
      if (pushed_) {
        st_.PopSkips();
      }
    }
    SkipsScope(const SkipsScope&) = delete;
    SkipsScope& operator=(const SkipsScope&) = delete;

   private:
    ValidationState& st_;
    bool pushed_;
  };

  [[nodiscard]] bool HasRuntimeError() const noexcept { return has_runtime_error_; }

  [[nodiscard]] bool Stop() const noexcept {
    return has_runtime_error_ || (fail_fast_ && !violations_.empty());
  }

  bool SetRuntimeError(std::string_view msg) {
    if (!has_runtime_error_) {
      has_runtime_error_ = true;
      runtime_error_message_.assign(msg.data(), msg.size());
    }
    return true;
  }

  // Records a constraint violation (allocating a path snapshot only on failure)
  // and returns true if fail-fast demands an immediate exit.
  bool AddViolation(std::string_view rule_id,
                    std::string_view rule_path,
                    std::string_view code,
                    std::string_view message,
                    bool for_key,
                    bool shadow) {
    Violation v;
    v.field_path.reserve(path_len_);
    for (std::size_t idx = 0; idx < path_len_; ++idx) {
      const PathSlot& slot = PathSlotAt(idx);
      FieldPathElement elem;
      elem.field_number = slot.field_number;
      elem.field_name.assign(slot.field_name.data(), slot.field_name.size());
      elem.field_type = slot.field_type;
      elem.key_type = slot.key_type;
      elem.value_type = slot.value_type;
      switch (slot.subscript_kind) {
        case SubscriptKind::kNone:
          break;
        case SubscriptKind::kIndex:
          elem.subscript = Subscript::Index(slot.index_val);
          break;
        case SubscriptKind::kBoolKey:
          elem.subscript = Subscript::BoolKey(slot.bool_val);
          break;
        case SubscriptKind::kIntKey:
          elem.subscript = Subscript::IntKey(slot.int_val);
          break;
        case SubscriptKind::kUintKey:
          elem.subscript = Subscript::UintKey(slot.uint_val);
          break;
        case SubscriptKind::kStringKey:
          elem.subscript = Subscript::StringKey(std::string(slot.string_key));
          break;
      }
      v.field_path.push_back(std::move(elem));
    }
    v.rule_path.assign(rule_path.data(), rule_path.size());
    v.rule_id.assign(rule_id.data(), rule_id.size());
    v.code.assign(code.data(), code.size());
    v.message.assign(message.data(), message.size());
    v.for_key = for_key;
    v.shadow = shadow;
    violations_.push_back(std::move(v));
    return fail_fast_;
  }

  [[nodiscard]] ValidationResult IntoResult() noexcept {
    if (has_runtime_error_) {
      return ValidationResult::FromRuntimeError(RuntimeError{std::move(runtime_error_message_)});
    }
    if (violations_.empty()) {
      return ValidationResult::Ok();
    }
    return ValidationResult::FromViolations(std::move(violations_));
  }

  // Checks FieldMask, configured skipped_fields, and static scoped skips without
  // allocating path strings on the hot path.
  [[nodiscard]] bool ShouldSkipField(std::string_view field_name) const noexcept {
    if (skipped_fields_.empty() && skip_len_ == 0 && field_mask_.empty()) {
      return false;
    }
    return ShouldSkipFieldSlow(field_name);
  }

 private:
  struct PathSlot {
    std::int32_t field_number = 0;
    std::string_view field_name;
    std::int32_t field_type = 0;
    std::int32_t key_type = 0;
    std::int32_t value_type = 0;
    SubscriptKind subscript_kind = SubscriptKind::kNone;
    std::uint64_t index_val = 0;
    bool bool_val = false;
    std::int64_t int_val = 0;
    std::uint64_t uint_val = 0;
    std::string_view string_key;
  };

  struct SkipScope {
    std::size_t depth = 0;
    std::span<const std::string_view> fields;
  };

  explicit ValidationState(bool fail_fast) noexcept : fail_fast_(fail_fast) {}

  [[nodiscard]] PathSlot& TopSlot() noexcept {
    if (path_len_ <= kInlinePathCap) {
      return path_buf_[path_len_ - 1];
    }
    return path_overflow_[path_len_ - kInlinePathCap - 1];
  }

  [[nodiscard]] const PathSlot& PathSlotAt(std::size_t idx) const noexcept {
    if (idx < kInlinePathCap) {
      return path_buf_[idx];
    }
    return path_overflow_[idx - kInlinePathCap];
  }

  [[nodiscard]] const SkipScope& SkipScopeAt(std::size_t idx) const noexcept {
    if (idx < kInlineSkipCap) {
      return skip_buf_[idx];
    }
    return skip_overflow_[idx - kInlineSkipCap];
  }

  [[nodiscard]] bool ShouldSkipFieldSlow(std::string_view field_name) const noexcept {
    if (MatchesConfiguredSkip(field_name) || MatchesScopedSkip(field_name)) {
      return true;
    }
    return !field_mask_.empty() && !MatchesAnyFieldMask(field_name);
  }

  [[nodiscard]] bool MatchesConfiguredSkip(std::string_view field_name) const noexcept {
    const std::size_t count = skipped_fields_.size();
    for (std::size_t i = 0; i < count; ++i) {
      if (PathMatchesRelative(0, field_name, skipped_fields_[i])) {
        return true;
      }
    }
    return false;
  }

  [[nodiscard]] bool MatchesScopedSkip(std::string_view field_name) const noexcept {
    for (std::size_t i = 0; i < skip_len_; ++i) {
      const SkipScope& scope = SkipScopeAt(i);
      if (path_len_ < scope.depth) {
        continue;
      }
      for (std::string_view skip : scope.fields) {
        if (PathMatchesRelative(scope.depth, field_name, skip)) {
          return true;
        }
      }
    }
    return false;
  }

  [[nodiscard]] bool MatchesAnyFieldMask(std::string_view field_name) const noexcept {
    const std::size_t count = field_mask_.size();
    for (std::size_t i = 0; i < count; ++i) {
      if (PathIntersectsMask(field_name, field_mask_[i])) {
        return true;
      }
    }
    return false;
  }

  [[nodiscard]] bool PathMatchesRelative(std::size_t start_depth,
                                         std::string_view field_name,
                                         std::string_view target) const noexcept {
    std::string_view rem = target;
    for (std::size_t idx = start_depth; idx < path_len_; ++idx) {
      const std::string_view seg = PathSlotAt(idx).field_name;
      if (!rem.starts_with(seg)) {
        return false;
      }
      rem.remove_prefix(seg.size());
      if (rem.empty()) {
        return true;
      }
      if (rem.front() != '.') {
        return false;
      }
      rem.remove_prefix(1);
    }
    return rem == field_name;
  }

  [[nodiscard]] bool PathIntersectsMask(std::string_view field_name,
                                        std::string_view mask) const noexcept {
    std::string_view rem = mask;
    for (std::size_t idx = 0; idx < path_len_; ++idx) {
      const std::string_view seg = PathSlotAt(idx).field_name;
      if (!rem.starts_with(seg)) {
        return false;
      }
      rem.remove_prefix(seg.size());
      if (rem.empty()) {
        return true;
      }
      if (rem.front() != '.') {
        return false;
      }
      rem.remove_prefix(1);
    }
    if (!rem.starts_with(field_name)) {
      return false;
    }
    rem.remove_prefix(field_name.size());
    return rem.empty() || rem.front() == '.';
  }

  bool fail_fast_ = true;
  bool include_shadow_ = false;
  StringListView field_mask_;
  StringListView skipped_fields_;
  StringListView contexts_;
  std::optional<NanoTime> now_;
  std::array<PathSlot, kInlinePathCap> path_buf_{};
  std::size_t path_len_ = 0;
  std::vector<PathSlot> path_overflow_;
  std::array<SkipScope, kInlineSkipCap> skip_buf_{};
  std::size_t skip_len_ = 0;
  std::vector<SkipScope> skip_overflow_;
  std::vector<Violation> violations_;
  bool has_runtime_error_ = false;
  std::string runtime_error_message_;
};

// Maps active caller contexts (or message defaults when active is empty) onto a
// 64-bit bitmask corresponding to the message's sorted known context names (0 allocs).
inline std::uint64_t ResolveContextMask(StringListView active,
                                        std::span<const std::string_view> defaults,
                                        std::span<const std::string_view> known) noexcept {
  if (known.empty()) {
    return 0;
  }
  std::uint64_t mask = 0;
  if (!active.empty()) {
    const std::size_t n = active.size();
    for (std::size_t a = 0; a < n; ++a) {
      const std::string_view name = active[a];
      for (std::size_t idx = 0; idx < known.size() && idx < 64; ++idx) {
        if (known[idx] == name) {
          mask |= (std::uint64_t{1} << idx);
          break;
        }
      }
    }
  } else {
    for (std::string_view name : defaults) {
      for (std::size_t idx = 0; idx < known.size() && idx < 64; ++idx) {
        if (known[idx] == name) {
          mask |= (std::uint64_t{1} << idx);
          break;
        }
      }
    }
  }
  return mask;
}

// Evaluates include/skip context bitmasks in 2 CPU instructions (0 allocs).
inline constexpr bool ContextAllows(std::uint64_t active_mask,
                                    std::uint64_t required_mask,
                                    std::uint64_t skip_mask) noexcept {
  if (skip_mask != 0 && (active_mask & skip_mask) != 0) {
    return false;
  }
  if (required_mask != 0 && (active_mask & required_mask) == 0) {
    return false;
  }
  return true;
}

}  // namespace easyvalidate

#endif  // EASYVALIDATE_STATE_HPP_
