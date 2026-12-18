using System;
using EasyP.Examples.Legacy.V1;
using EasyP.Examples.Orders.V1;
using EasyP.Validate.Runtime;
using Google.Protobuf.WellKnownTypes;
using Xunit;

namespace EasyP.Examples.BasicCSharp.PackageMode
{
    public sealed class PackageModeTests
    {
        private static readonly DateTimeOffset FixedNow = new DateTimeOffset(2026, 6, 15, 12, 0, 0, TimeSpan.Zero);

        private static CreateOrderRequest ValidCreateOrder()
        {
            return new CreateOrderRequest
            {
                CustomerEmail = "alice@example.com",
                TotalCents = 2500,
                Status = OrderStatus.Pending,
                Shipping = new ShippingAddress
                {
                    City = "Tbilisi",
                    PostalCode = "01001",
                },
                CreatedAt = Timestamp.FromDateTimeOffset(FixedNow.AddMinutes(-10)),
                DeliverBy = Timestamp.FromDateTimeOffset(FixedNow.AddHours(2)),
                Category = new CategoryNode
                {
                    Name = "Electronics",
                    Children =
                    {
                        new CategoryNode { Name = "Audio" },
                    },
                },
            };
        }

        [Fact]
        public void PackageRuntimeAssemblyIsReferenced()
        {
            Assert.Equal("EasyP.Validate.Runtime", typeof(IValidatable).Assembly.GetName().Name);
            Assert.NotEqual(typeof(CreateOrderRequest).Assembly, typeof(IValidatable).Assembly);
        }

        [Fact]
        public void ValidCreateOrderAndEmitEmptyAndSkippedFieldsPass()
        {
            CreateOrderRequest req = ValidCreateOrder();
            ValidateOptions opts = ValidateOptions.CreateBuilder()
                .WithContexts("create")
                .WithNow(FixedNow)
                .Build();
            req.ValidateWithOptions(opts);

            // emit_empty=true generates IValidatable on EmptyNote even with zero rules.
            IValidatable note = new EmptyNote { Text = "hello" };
            note.Validate();
            note.ValidateAll();
            note.ValidateWithOptions(opts);
        }

        [Fact]
        public void DualCodesContextsNestedShadowWithNowAndRecursiveMessages()
        {
            Assert.Equal("ORD_CUSTOMER_EMAIL_INVALID", OrdersValidationCodes.OrdCustomerEmailInvalid);
            Assert.Equal("ORD_POSTAL_CODE_INVALID", OrdersValidationCodes.OrdPostalCodeInvalid);
            Assert.Equal("ORD_SHADOW_HIGH_VALUE", OrdersValidationCodes.OrdShadowHighValue);
            Assert.Equal("ORD_DELIVERY_WINDOW_INVALID", OrdersValidationCodes.OrdDeliveryWindowInvalid);
            Assert.Equal("ORD_CATEGORY_NAME_INVALID", OrdersValidationCodes.OrdCategoryNameInvalid);

            // Context "create" triggers customer_email, nested postal_code, WithNow deliver_by, CEL window, recursive category, and shadow rule.
            var bad = new CreateOrderRequest
            {
                CustomerEmail = "not-an-email",
                TotalCents = 200_000, // triggers shadow rule when IncludeShadow=true
                Status = OrderStatus.Pending,
                Shipping = new ShippingAddress
                {
                    City = "Tbilisi",
                    PostalCode = "ABCDE", // violates nested ^[0-9]{5}$
                },
                CreatedAt = Timestamp.FromDateTimeOffset(FixedNow),
                DeliverBy = Timestamp.FromDateTimeOffset(FixedNow.AddMinutes(-5)), // violates gt_now + delivery_window
                Category = new CategoryNode
                {
                    Name = "Root",
                    Children =
                    {
                        new CategoryNode { Name = "X" }, // recursive violation (min_len 2)
                    },
                },
            };

            ValidateOptions withoutShadow = ValidateOptions.CreateBuilder()
                .WithCollectAll()
                .WithContexts("create")
                .WithNow(FixedNow)
                .Build();
            ValidationException exNoShadow = Assert.Throws<ValidationException>(() => bad.ValidateWithOptions(withoutShadow));
            Assert.True(exNoShadow.HasCode(OrdersValidationCodes.OrdCustomerEmailInvalid));
            Assert.True(exNoShadow.HasCode(OrdersValidationCodes.OrdPostalCodeInvalid));
            Assert.True(exNoShadow.HasCode(OrdersValidationCodes.OrdDeliverByPast));
            Assert.True(exNoShadow.HasCode(OrdersValidationCodes.OrdDeliveryWindowInvalid));
            Assert.True(exNoShadow.HasCode(OrdersValidationCodes.OrdCategoryNameInvalid));
            Assert.False(exNoShadow.HasCode(OrdersValidationCodes.OrdShadowHighValue));

            ValidateOptions withShadow = ValidateOptions.CreateBuilder()
                .WithCollectAll()
                .WithContexts("create")
                .WithIncludeShadow(true)
                .WithNow(FixedNow)
                .Build();
            ValidationException exShadow = Assert.Throws<ValidationException>(() => bad.ValidateWithOptions(withShadow));
            Assert.True(exShadow.HasCode(OrdersValidationCodes.OrdShadowHighValue));
            Assert.Contains(exShadow.Violations, v => v.Shadow && v.Code == OrdersValidationCodes.OrdShadowHighValue);
        }

        [Fact]
        public void PatchContextAndFieldMaskAndFieldMaskField()
        {
            // "patch" context requires UUID id, skips "create"-only customer_email.
            var patchReq = new CreateOrderRequest
            {
                Id = "550e8400-e29b-41d4-a716-446655440000",
                TotalCents = 500,
                Status = OrderStatus.Confirmed,
                UpdateMask = new FieldMask { Paths = { "id", "total_cents" } },
            };
            ValidateOptions patchOpts = ValidateOptions.CreateBuilder()
                .WithContexts("patch")
                .WithNow(FixedNow)
                .Build();
            patchReq.ValidateWithOptions(patchOpts);

            // Runtime WithFieldMask overrides validation scope to just total_cents.
            var partialBad = new CreateOrderRequest
            {
                CustomerEmail = "bad",
                TotalCents = 0,
            };
            ValidateOptions maskOpts = ValidateOptions.CreateBuilder()
                .WithCollectAll()
                .WithContexts("create")
                .WithFieldMask("total_cents")
                .Build();
            ValidationException ex = Assert.Throws<ValidationException>(() => partialBad.ValidateWithOptions(maskOpts));
            Assert.Single(ex.Violations);
            Assert.True(ex.HasCode(OrdersValidationCodes.OrdTotalOutOfRange));
        }

        [Fact]
        public void BufValidateAndPgvDialectsWork()
        {
            var validItem = new BufValidateItem
            {
                Sku = "ABC-1234",
                Quantity = uint.MaxValue,
                HighId = 9223372036854775808UL,
            };
            validItem.Validate();

            var badItem = new BufValidateItem
            {
                Sku = "bad",
                Quantity = 0,
                HighId = 100UL,
            };
            ValidationException itemEx = Assert.Throws<ValidationException>(() => badItem.ValidateAll());
            Assert.Equal(3, itemEx.Violations.Count);
            Assert.True(itemEx.HasRuleId("string.pattern"));
            Assert.True(itemEx.HasRuleId("uint32.gte_lte"));
            Assert.True(itemEx.HasRuleId("uint64.gte"));

            var validProfile = new PgvProfile
            {
                Handle = "alice_dev",
                Email = "alice@easyp.tech",
                Tags = { "dotnet", "protobuf" },
            };
            validProfile.Validate();

            var badProfile = new PgvProfile
            {
                Handle = "😀", // 1 Unicode code point (2 UTF-16 chars!) -> must fail min_len: 3!
                Email = "not-email",
                Tags = { "dup", "dup" },
            };
            ValidationException pgvEx = Assert.Throws<ValidationException>(() => badProfile.ValidateAll());
            Assert.True(pgvEx.HasRuleId("string.min_len"));
            Assert.True(pgvEx.HasRuleId("string.email"));
            Assert.True(pgvEx.HasRuleId("repeated.unique"));
        }
    }
}
