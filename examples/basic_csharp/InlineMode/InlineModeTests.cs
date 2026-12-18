using System;
using EasyP.Examples.Legacy.V1;
using EasyP.Examples.Orders.V1;
using EasyP.Validate.Runtime;
using Google.Protobuf.WellKnownTypes;
using Xunit;

namespace EasyP.Examples.BasicCSharp.InlineMode
{
    public sealed class InlineModeTests
    {
        private static readonly DateTimeOffset FixedNow = new DateTimeOffset(2026, 6, 15, 12, 0, 0, TimeSpan.Zero);

        [Fact]
        public void InlineRuntimeLivesInsideCallerAssemblyWithZeroExternalRuntimeRef()
        {
            Assert.Equal(typeof(CreateOrderRequest).Assembly, typeof(IValidatable).Assembly);
            Assert.Equal(typeof(CreateOrderRequest).Assembly, typeof(FormatValidators).Assembly);
        }

        [Fact]
        public void AllFeaturesWorkInInlineMode()
        {
            var validOrder = new CreateOrderRequest
            {
                CustomerEmail = "bob@example.com",
                TotalCents = 4200,
                Status = OrderStatus.Confirmed,
                Shipping = new ShippingAddress
                {
                    City = "Batumi",
                    PostalCode = "60000",
                },
                CreatedAt = Timestamp.FromDateTimeOffset(FixedNow.AddMinutes(-5)),
                DeliverBy = Timestamp.FromDateTimeOffset(FixedNow.AddHours(1)),
                Category = new CategoryNode
                {
                    Name = "Books",
                    Children = { new CategoryNode { Name = "SciFi" } },
                },
            };
            ValidateOptions createOpts = ValidateOptions.CreateBuilder()
                .WithContexts("create")
                .WithNow(FixedNow)
                .Build();
            validOrder.ValidateWithOptions(createOpts);

            // emit_empty=true
            new EmptyNote { Text = "inline" }.Validate();

            // FieldMask + dual codes + shadow + nested + recursive
            var badOrder = new CreateOrderRequest
            {
                CustomerEmail = "bad",
                TotalCents = 500_000,
                Status = (OrderStatus)999,
                Shipping = new ShippingAddress
                {
                    City = "X",
                    PostalCode = "bad",
                },
                CreatedAt = Timestamp.FromDateTimeOffset(FixedNow),
                DeliverBy = Timestamp.FromDateTimeOffset(FixedNow.AddSeconds(-1)),
                Category = new CategoryNode { Name = "A" },
            };
            ValidateOptions allShadowOpts = ValidateOptions.CreateBuilder()
                .WithCollectAll()
                .WithContexts("create")
                .WithIncludeShadow(true)
                .WithNow(FixedNow)
                .Build();
            ValidationException ex = Assert.Throws<ValidationException>(() => badOrder.ValidateWithOptions(allShadowOpts));
            Assert.True(ex.HasCode(OrdersValidationCodes.OrdCustomerEmailInvalid));
            Assert.True(ex.HasCode(OrdersValidationCodes.OrdShipCityInvalid));
            Assert.True(ex.HasCode(OrdersValidationCodes.OrdPostalCodeInvalid));
            Assert.True(ex.HasCode(OrdersValidationCodes.OrdDeliverByPast));
            Assert.True(ex.HasCode(OrdersValidationCodes.OrdDeliveryWindowInvalid));
            Assert.True(ex.HasCode(OrdersValidationCodes.OrdShadowHighValue));
            Assert.True(ex.HasCode(OrdersValidationCodes.OrdCategoryNameInvalid));
            Assert.True(ex.HasRuleId("enum.defined_only"));

            // field_mask_field ("update_mask") restricts validation to specified paths.
            badOrder.UpdateMask = new FieldMask { Paths = { "shipping.city" } };
            ValidationException maskEx = Assert.Throws<ValidationException>(() => badOrder.ValidateWithOptions(createOpts));
            Assert.Single(maskEx.Violations);
            Assert.True(maskEx.HasCode(OrdersValidationCodes.OrdShipCityInvalid));

            // buf.validate + PGV dialects
            new BufValidateItem { Sku = "XYZ-9876", Quantity = 5, HighId = ulong.MaxValue }.Validate();
            new PgvProfile { Handle = "dev_user", Email = "dev@easyp.tech", Tags = { "a", "b" } }.Validate();
            ValidationException emojiEx = Assert.Throws<ValidationException>(() =>
                new PgvProfile { Handle = "😀😀", Email = "dev@easyp.tech", Tags = { "a" } }.Validate());
            Assert.True(emojiEx.HasRuleId("string.min_len"));
        }
    }
}
