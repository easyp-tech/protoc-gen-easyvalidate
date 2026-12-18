#ifndef BASIC_CPP_ORDERS_SUITE_HPP_
#define BASIC_CPP_ORDERS_SUITE_HPP_

#include <cstdio>
#include <string>
#include <string_view>

// Expects the caller to have already included either the package-mode or
// inline-mode generated header for `orders/v1/orders.proto`.

namespace basic_cpp_tests {

inline int g_failures = 0;

inline void Check(bool cond, const char* expr, int line) {
  if (!cond) {
    std::fprintf(stderr, "FAIL (line %d): %s\n", line, expr);
    ++g_failures;
  }
}

#define CHECK(expr) ::basic_cpp_tests::Check(static_cast<bool>(expr), #expr, __LINE__)

inline bool HasField(const ::easyvalidate::ValidationError& err, std::string_view path) {
  for (const auto& v : err.violations) {
    if (v.FieldPathString() == path) {
      return true;
    }
  }
  return false;
}

inline ::orders::v1::CreateOrderRequest MakeValidCreateOrder() {
  ::orders::v1::CreateOrderRequest req;
  req.set_customer_email("alice@example.com");
  req.set_total_cents(2500);
  req.set_status(::orders::v1::ORDER_STATUS_PENDING);
  auto* ship = req.mutable_shipping();
  ship->set_city("Moscow");
  ship->set_postal_code("10100");
  // internal_notes intentionally empty — skipped via skipped_fields: ["internal_notes"]!
  req.mutable_created_at()->set_seconds(1'700'000'000);
  req.mutable_deliver_by()->set_seconds(1'700'086'400);
  req.mutable_expires_at()->set_seconds(1'800'000'000);
  req.set_const_("express");
  req.set_phone("+1234567890");
  return req;
}

inline int RunFullOrdersSuite() {
  using namespace ::orders::v1;
  using ::easyvalidate::NanoTime;
  using ::easyvalidate::ValidateOptions;

  const NanoTime fixed_now(1'750'000'000, 0);

  // 1. Valid CreateOrderRequest under default context ("create") with fixed Now.
  {
    auto req = MakeValidCreateOrder();
    ValidateOptions opts;
    opts.now = fixed_now;
    auto res = Validate(req, opts);
    CHECK(res.ok());
  }

  // 2. Dual error codes + custom error_message + fail-fast vs collect-all.
  {
    CreateOrderRequest req;
    req.set_customer_email("not-an-email");
    req.set_total_cents(0);
    req.set_status(ORDER_STATUS_UNSPECIFIED);
    req.mutable_shipping()->set_city("X");
    req.mutable_shipping()->set_postal_code("BAD");
    req.mutable_created_at()->set_seconds(1'700'086'400);
    req.mutable_deliver_by()->set_seconds(1'700'000'000);
    req.mutable_expires_at()->set_seconds(1'700'000'000);
    req.set_const_("invalid");
    // contact oneof left unset -> required violation too.

    ValidateOptions ff_opts;
    ff_opts.fail_fast = true;
    ff_opts.now = fixed_now;
    auto ff = Validate(req, ff_opts);
    CHECK(ff.is_validation_error());
    CHECK(ff.validation_error().violations.size() == 1);

    ValidateOptions all_opts;
    all_opts.fail_fast = false;
    all_opts.now = fixed_now;
    auto all = Validate(req, all_opts);
    CHECK(all.is_validation_error());
    CHECK(all.validation_error().HasCode(kCodeOrdCustomerEmailInvalid));
    CHECK(all.validation_error().HasCode(kCodeOrdTotalOutOfRange));
    CHECK(all.validation_error().HasCode(kCodeOrdShipCityInvalid));
    CHECK(all.validation_error().HasCode(kCodeOrdShipPostalInvalid));
    CHECK(all.validation_error().HasCode(kCodeOrdDeliveryWindowInvalid));
    CHECK(all.validation_error().HasCode(kCodeOrdOrderExpired));
    CHECK(all.validation_error().HasCode(kCodeOrdOrderTypeInvalid));
    CHECK(HasField(all.validation_error(), "customer_email"));
    CHECK(HasField(all.validation_error(), "shipping.postal_code"));

    bool saw_custom_msg = false;
    for (const auto& v : all.validation_error().violations) {
      if (v.code == kCodeOrdCustomerEmailInvalid &&
          v.message == "Provide a valid customer email address") {
        saw_custom_msg = true;
      }
    }
    CHECK(saw_custom_msg);
  }

  // 3. Contexts ("patch" activates `id`, skips `customer_email`).
  {
    auto req = MakeValidCreateOrder();
    req.set_customer_email("ignored-in-patch");
    req.set_id("not-a-uuid");
    ValidateOptions opts;
    opts.fail_fast = false;
    opts.now = fixed_now;
    opts.contexts = {"patch"};
    auto res = Validate(req, opts);
    CHECK(res.is_validation_error());
    CHECK(res.validation_error().HasCode(kCodeOrdIdInvalid));
    CHECK(!res.validation_error().HasCode(kCodeOrdCustomerEmailInvalid));

    req.set_id("550e8400-e29b-41d4-a716-446655440000");
    auto res_ok = Validate(req, opts);
    CHECK(res_ok.ok());
  }

  // 4. FieldMask ("update_mask" restricts validated fields).
  {
    CreateOrderRequest req;
    req.set_total_cents(500);
    req.set_customer_email("bad-email-outside-mask");
    req.mutable_update_mask()->add_paths("total_cents");
    ValidateOptions opts;
    opts.fail_fast = false;
    opts.now = fixed_now;
    auto res = Validate(req, opts);
    CHECK(res.ok());

    req.set_total_cents(-5);
    auto res_fail = Validate(req, opts);
    CHECK(res_fail.is_validation_error());
    CHECK(res_fail.validation_error().HasCode(kCodeOrdTotalOutOfRange));
    CHECK(!res_fail.validation_error().HasCode(kCodeOrdCustomerEmailInvalid));
  }

  // 5. Shadow rule (promo_code ignored unless opts.include_shadow == true).
  {
    auto req = MakeValidCreateOrder();
    req.set_promo_code("BAD");
    ValidateOptions opts;
    opts.WithFailFast(false).WithNow(fixed_now).WithShadowRules(false);
    CHECK(Validate(req, opts).ok());

    opts.WithShadowRules(true);
    auto res_shadow = Validate(req, opts);
    CHECK(res_shadow.is_validation_error());
    CHECK(res_shadow.validation_error().HasCode(kCodeOrdPromoCodeShadow));
    CHECK(!res_shadow.validation_error().violations.empty() &&
          res_shadow.validation_error().violations[0].shadow);

    req.set_promo_code("PROMO-2026");
    CHECK(Validate(req, opts).ok());
  }

  // 6. C++ reserved keyword oneof branch (`default` -> `default_()`).
  {
    auto req = MakeValidCreateOrder();
    req.set_default_("ab");  // min_len: 3
    ValidateOptions opts;
    opts.now = fixed_now;
    auto res = Validate(req, opts);
    CHECK(res.is_validation_error());
    CHECK(res.validation_error().HasCode(kCodeOrdContactDefaultInvalid));

    req.set_default_("abc");
    CHECK(Validate(req, opts).ok());
  }

  // 7. Standalone ShippingAddress validates `internal_notes` (only skipped when embedded in CreateOrderRequest).
  {
    ShippingAddress addr;
    addr.set_city("Paris");
    auto res = ValidateAll(addr);
    CHECK(res.is_validation_error());
    CHECK(HasField(res.validation_error(), "internal_notes"));

    addr.set_internal_notes("leave at door");
    CHECK(Validate(addr).ok());
  }

  // 8. WithNow time boundary (`expires_at` gt_now).
  {
    auto req = MakeValidCreateOrder();
    ValidateOptions future_opts;
    future_opts.now = NanoTime(1'800'000'001, 0);
    auto res = Validate(req, future_opts);
    CHECK(res.is_validation_error());
    CHECK(res.validation_error().HasCode(kCodeOrdOrderExpired));
  }

  // 9. buf.validate dialect + CEL + repeated unique.
  {
    BufProfile prof;
    prof.set_handle("alice_42");
    prof.set_email("alice@example.com");
    prof.add_tags("cpp");
    prof.add_tags("proto");
    CHECK(Validate(prof).ok());

    prof.add_tags("cpp");  // duplicate
    auto dup = ValidateAll(prof);
    CHECK(dup.is_validation_error());
    CHECK(HasField(dup.validation_error(), "tags"));

    BufProfile bad_cel;
    bad_cel.set_handle("abc");
    bad_cel.set_email("abc");  // handle == email + invalid email
    auto res = ValidateAll(bad_cel);
    CHECK(res.is_validation_error());
    CHECK(res.validation_error().HasRuleID("profile.handle_matches_email"));
  }

  // 10. Legacy PGV (validate.rules) dialect.
  {
    LegacyPayment pay;
    pay.set_currency("USD");
    pay.set_amount_cents(100);
    CHECK(Validate(pay).ok());

    pay.set_currency("JPY");
    pay.set_amount_cents(0);
    auto res = ValidateAll(pay);
    CHECK(res.is_validation_error());
    CHECK(res.validation_error().violations.size() == 2);
  }

  // 11. Recursive message (`OrgNode`).
  {
    OrgNode root;
    root.set_code("HQ");
    root.mutable_parent()->set_code("CORP");
    auto* child = root.add_children();
    child->set_code("ENG");
    auto* leaf = child->add_children();
    leaf->set_code("bad");
    auto res = ValidateAll(root);
    CHECK(res.is_validation_error());
    CHECK(res.validation_error().HasCode(kCodeOrdOrgCodeInvalid));
    CHECK(HasField(res.validation_error(), "children[0].children[0].code"));

    leaf->set_code("PLAT");
    CHECK(Validate(root).ok());
  }

  // 12. emit_empty=true message (`AuditMarker`).
  {
    AuditMarker marker;
    marker.set_trace_id("trace-123");
    CHECK(Validate(marker).ok());
    CHECK(ValidateAll(marker).ok());
  }

  return g_failures;
}

#undef CHECK

}  // namespace basic_cpp_tests

#endif  // BASIC_CPP_ORDERS_SUITE_HPP_
