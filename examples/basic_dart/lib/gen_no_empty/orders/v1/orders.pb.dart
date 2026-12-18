// This is a generated file - do not edit.
//
// Generated from orders/v1/orders.proto.

// @dart = 3.3

// ignore_for_file: annotate_overrides, camel_case_types, comment_references
// ignore_for_file: constant_identifier_names
// ignore_for_file: curly_braces_in_flow_control_structures
// ignore_for_file: deprecated_member_use_from_same_package, library_prefixes
// ignore_for_file: non_constant_identifier_names, prefer_relative_imports

import 'dart:core' as $core;

import 'package:fixnum/fixnum.dart' as $fixnum;
import 'package:protobuf/protobuf.dart' as $pb;
import 'package:protobuf/well_known_types/google/protobuf/field_mask.pb.dart'
    as $1;
import 'package:protobuf/well_known_types/google/protobuf/timestamp.pb.dart'
    as $0;

import 'orders.pbenum.dart';

export 'package:protobuf/protobuf.dart' show GeneratedMessageGenericExtensions;

export 'orders.pbenum.dart';

class ShippingAddress extends $pb.GeneratedMessage {
  factory ShippingAddress({
    $core.String? city,
    $core.String? postalCode,
    $core.String? internalNotes,
  }) {
    final result = ShippingAddress._();
    if (city != null) result.city = city;
    if (postalCode != null) result.postalCode = postalCode;
    if (internalNotes != null) result.internalNotes = internalNotes;
    return result;
  }

  ShippingAddress._();

  factory ShippingAddress.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ShippingAddress()..mergeFromBuffer(data, registry);
  factory ShippingAddress.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ShippingAddress()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ShippingAddress',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'orders.v1'),
      createEmptyInstance: ShippingAddress.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'city')
    ..aOS(2, _omitFieldNames ? '' : 'postalCode')
    ..aOS(3, _omitFieldNames ? '' : 'internalNotes')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ShippingAddress clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ShippingAddress copyWith(void Function(ShippingAddress) updates) =>
      super.copyWith((message) => updates(message as ShippingAddress))
          as ShippingAddress;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use ShippingAddress() / ShippingAddress.new instead')
  static ShippingAddress create() => ShippingAddress._();
  static $pb.GeneratedMessage $_createMessage() => ShippingAddress._();
  @$core.override
  ShippingAddress createEmptyInstance() => ShippingAddress._();
  @$core.pragma('dart2js:noInline')
  static ShippingAddress getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<ShippingAddress>(
          ShippingAddress.$_createMessage);
  static ShippingAddress? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get city => $_getSZ(0);
  @$pb.TagNumber(1)
  set city($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasCity() => $_has(0);
  @$pb.TagNumber(1)
  void clearCity() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get postalCode => $_getSZ(1);
  @$pb.TagNumber(2)
  set postalCode($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasPostalCode() => $_has(1);
  @$pb.TagNumber(2)
  void clearPostalCode() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get internalNotes => $_getSZ(2);
  @$pb.TagNumber(3)
  set internalNotes($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasInternalNotes() => $_has(2);
  @$pb.TagNumber(3)
  void clearInternalNotes() => $_clearField(3);
}

class CreateOrderRequest extends $pb.GeneratedMessage {
  factory CreateOrderRequest({
    $core.String? id,
    $core.String? customerEmail,
    $fixnum.Int64? totalCents,
    OrderStatus? status,
    ShippingAddress? shipping,
    $core.String? promoCode,
    $0.Timestamp? createdAt,
    $0.Timestamp? deliverBy,
    $0.Timestamp? expiresAt,
    $1.FieldMask? updateMask,
  }) {
    final result = CreateOrderRequest._();
    if (id != null) result.id = id;
    if (customerEmail != null) result.customerEmail = customerEmail;
    if (totalCents != null) result.totalCents = totalCents;
    if (status != null) result.status = status;
    if (shipping != null) result.shipping = shipping;
    if (promoCode != null) result.promoCode = promoCode;
    if (createdAt != null) result.createdAt = createdAt;
    if (deliverBy != null) result.deliverBy = deliverBy;
    if (expiresAt != null) result.expiresAt = expiresAt;
    if (updateMask != null) result.updateMask = updateMask;
    return result;
  }

  CreateOrderRequest._();

  factory CreateOrderRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      CreateOrderRequest()..mergeFromBuffer(data, registry);
  factory CreateOrderRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      CreateOrderRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'CreateOrderRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'orders.v1'),
      createEmptyInstance: CreateOrderRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..aOS(2, _omitFieldNames ? '' : 'customerEmail')
    ..aInt64(3, _omitFieldNames ? '' : 'totalCents')
    ..aE<OrderStatus>(4, _omitFieldNames ? '' : 'status',
        enumValues: OrderStatus.values)
    ..aOM<ShippingAddress>(5, _omitFieldNames ? '' : 'shipping',
        subBuilder: ShippingAddress.$_createMessage)
    ..aOS(6, _omitFieldNames ? '' : 'promoCode')
    ..aOM<$0.Timestamp>(7, _omitFieldNames ? '' : 'createdAt',
        subBuilder: $0.Timestamp.$_createMessage)
    ..aOM<$0.Timestamp>(8, _omitFieldNames ? '' : 'deliverBy',
        subBuilder: $0.Timestamp.$_createMessage)
    ..aOM<$0.Timestamp>(9, _omitFieldNames ? '' : 'expiresAt',
        subBuilder: $0.Timestamp.$_createMessage)
    ..aOM<$1.FieldMask>(10, _omitFieldNames ? '' : 'updateMask',
        subBuilder: $1.FieldMask.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  CreateOrderRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  CreateOrderRequest copyWith(void Function(CreateOrderRequest) updates) =>
      super.copyWith((message) => updates(message as CreateOrderRequest))
          as CreateOrderRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use CreateOrderRequest() / CreateOrderRequest.new instead')
  static CreateOrderRequest create() => CreateOrderRequest._();
  static $pb.GeneratedMessage $_createMessage() => CreateOrderRequest._();
  @$core.override
  CreateOrderRequest createEmptyInstance() => CreateOrderRequest._();
  @$core.pragma('dart2js:noInline')
  static CreateOrderRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<CreateOrderRequest>(
          CreateOrderRequest.$_createMessage);
  static CreateOrderRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get customerEmail => $_getSZ(1);
  @$pb.TagNumber(2)
  set customerEmail($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasCustomerEmail() => $_has(1);
  @$pb.TagNumber(2)
  void clearCustomerEmail() => $_clearField(2);

  @$pb.TagNumber(3)
  $fixnum.Int64 get totalCents => $_getI64(2);
  @$pb.TagNumber(3)
  set totalCents($fixnum.Int64 value) => $_setInt64(2, value);
  @$pb.TagNumber(3)
  $core.bool hasTotalCents() => $_has(2);
  @$pb.TagNumber(3)
  void clearTotalCents() => $_clearField(3);

  @$pb.TagNumber(4)
  OrderStatus get status => $_getN(3);
  @$pb.TagNumber(4)
  set status(OrderStatus value) => $_setField(4, value);
  @$pb.TagNumber(4)
  $core.bool hasStatus() => $_has(3);
  @$pb.TagNumber(4)
  void clearStatus() => $_clearField(4);

  @$pb.TagNumber(5)
  ShippingAddress get shipping => $_getN(4);
  @$pb.TagNumber(5)
  set shipping(ShippingAddress value) => $_setField(5, value);
  @$pb.TagNumber(5)
  $core.bool hasShipping() => $_has(4);
  @$pb.TagNumber(5)
  void clearShipping() => $_clearField(5);
  @$pb.TagNumber(5)
  ShippingAddress ensureShipping() => $_ensure(4);

  @$pb.TagNumber(6)
  $core.String get promoCode => $_getSZ(5);
  @$pb.TagNumber(6)
  set promoCode($core.String value) => $_setString(5, value);
  @$pb.TagNumber(6)
  $core.bool hasPromoCode() => $_has(5);
  @$pb.TagNumber(6)
  void clearPromoCode() => $_clearField(6);

  @$pb.TagNumber(7)
  $0.Timestamp get createdAt => $_getN(6);
  @$pb.TagNumber(7)
  set createdAt($0.Timestamp value) => $_setField(7, value);
  @$pb.TagNumber(7)
  $core.bool hasCreatedAt() => $_has(6);
  @$pb.TagNumber(7)
  void clearCreatedAt() => $_clearField(7);
  @$pb.TagNumber(7)
  $0.Timestamp ensureCreatedAt() => $_ensure(6);

  @$pb.TagNumber(8)
  $0.Timestamp get deliverBy => $_getN(7);
  @$pb.TagNumber(8)
  set deliverBy($0.Timestamp value) => $_setField(8, value);
  @$pb.TagNumber(8)
  $core.bool hasDeliverBy() => $_has(7);
  @$pb.TagNumber(8)
  void clearDeliverBy() => $_clearField(8);
  @$pb.TagNumber(8)
  $0.Timestamp ensureDeliverBy() => $_ensure(7);

  @$pb.TagNumber(9)
  $0.Timestamp get expiresAt => $_getN(8);
  @$pb.TagNumber(9)
  set expiresAt($0.Timestamp value) => $_setField(9, value);
  @$pb.TagNumber(9)
  $core.bool hasExpiresAt() => $_has(8);
  @$pb.TagNumber(9)
  void clearExpiresAt() => $_clearField(9);
  @$pb.TagNumber(9)
  $0.Timestamp ensureExpiresAt() => $_ensure(8);

  @$pb.TagNumber(10)
  $1.FieldMask get updateMask => $_getN(9);
  @$pb.TagNumber(10)
  set updateMask($1.FieldMask value) => $_setField(10, value);
  @$pb.TagNumber(10)
  $core.bool hasUpdateMask() => $_has(9);
  @$pb.TagNumber(10)
  void clearUpdateMask() => $_clearField(10);
  @$pb.TagNumber(10)
  $1.FieldMask ensureUpdateMask() => $_ensure(9);
}

/// buf.validate dialect showcase.
class BufProfile extends $pb.GeneratedMessage {
  factory BufProfile({
    $core.String? handle,
    $core.String? email,
    $core.Iterable<$core.String>? tags,
  }) {
    final result = BufProfile._();
    if (handle != null) result.handle = handle;
    if (email != null) result.email = email;
    if (tags != null) result.tags.addAll(tags);
    return result;
  }

  BufProfile._();

  factory BufProfile.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      BufProfile()..mergeFromBuffer(data, registry);
  factory BufProfile.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      BufProfile()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'BufProfile',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'orders.v1'),
      createEmptyInstance: BufProfile.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'handle')
    ..aOS(2, _omitFieldNames ? '' : 'email')
    ..pPS(3, _omitFieldNames ? '' : 'tags')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  BufProfile clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  BufProfile copyWith(void Function(BufProfile) updates) =>
      super.copyWith((message) => updates(message as BufProfile)) as BufProfile;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use BufProfile() / BufProfile.new instead')
  static BufProfile create() => BufProfile._();
  static $pb.GeneratedMessage $_createMessage() => BufProfile._();
  @$core.override
  BufProfile createEmptyInstance() => BufProfile._();
  @$core.pragma('dart2js:noInline')
  static BufProfile getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<BufProfile>(BufProfile.$_createMessage);
  static BufProfile? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get handle => $_getSZ(0);
  @$pb.TagNumber(1)
  set handle($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasHandle() => $_has(0);
  @$pb.TagNumber(1)
  void clearHandle() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get email => $_getSZ(1);
  @$pb.TagNumber(2)
  set email($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasEmail() => $_has(1);
  @$pb.TagNumber(2)
  void clearEmail() => $_clearField(2);

  @$pb.TagNumber(3)
  $pb.PbList<$core.String> get tags => $_getList(2);
}

/// Legacy PGV (validate.rules) dialect showcase.
class LegacyPayment extends $pb.GeneratedMessage {
  factory LegacyPayment({
    $core.String? currency,
    $fixnum.Int64? amountCents,
  }) {
    final result = LegacyPayment._();
    if (currency != null) result.currency = currency;
    if (amountCents != null) result.amountCents = amountCents;
    return result;
  }

  LegacyPayment._();

  factory LegacyPayment.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      LegacyPayment()..mergeFromBuffer(data, registry);
  factory LegacyPayment.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      LegacyPayment()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'LegacyPayment',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'orders.v1'),
      createEmptyInstance: LegacyPayment.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'currency')
    ..aInt64(2, _omitFieldNames ? '' : 'amountCents')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  LegacyPayment clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  LegacyPayment copyWith(void Function(LegacyPayment) updates) =>
      super.copyWith((message) => updates(message as LegacyPayment))
          as LegacyPayment;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use LegacyPayment() / LegacyPayment.new instead')
  static LegacyPayment create() => LegacyPayment._();
  static $pb.GeneratedMessage $_createMessage() => LegacyPayment._();
  @$core.override
  LegacyPayment createEmptyInstance() => LegacyPayment._();
  @$core.pragma('dart2js:noInline')
  static LegacyPayment getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<LegacyPayment>(
          LegacyPayment.$_createMessage);
  static LegacyPayment? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get currency => $_getSZ(0);
  @$pb.TagNumber(1)
  set currency($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasCurrency() => $_has(0);
  @$pb.TagNumber(1)
  void clearCurrency() => $_clearField(1);

  @$pb.TagNumber(2)
  $fixnum.Int64 get amountCents => $_getI64(1);
  @$pb.TagNumber(2)
  set amountCents($fixnum.Int64 value) => $_setInt64(1, value);
  @$pb.TagNumber(2)
  $core.bool hasAmountCents() => $_has(1);
  @$pb.TagNumber(2)
  void clearAmountCents() => $_clearField(2);
}

/// Recursive message hierarchy showcase.
class OrgNode extends $pb.GeneratedMessage {
  factory OrgNode({
    $core.String? code,
    OrgNode? parent,
    $core.Iterable<OrgNode>? children,
  }) {
    final result = OrgNode._();
    if (code != null) result.code = code;
    if (parent != null) result.parent = parent;
    if (children != null) result.children.addAll(children);
    return result;
  }

  OrgNode._();

  factory OrgNode.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      OrgNode()..mergeFromBuffer(data, registry);
  factory OrgNode.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      OrgNode()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'OrgNode',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'orders.v1'),
      createEmptyInstance: OrgNode.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'code')
    ..aOM<OrgNode>(2, _omitFieldNames ? '' : 'parent',
        subBuilder: OrgNode.$_createMessage)
    ..pPM<OrgNode>(3, _omitFieldNames ? '' : 'children',
        subBuilder: OrgNode.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  OrgNode clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  OrgNode copyWith(void Function(OrgNode) updates) =>
      super.copyWith((message) => updates(message as OrgNode)) as OrgNode;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use OrgNode() / OrgNode.new instead')
  static OrgNode create() => OrgNode._();
  static $pb.GeneratedMessage $_createMessage() => OrgNode._();
  @$core.override
  OrgNode createEmptyInstance() => OrgNode._();
  @$core.pragma('dart2js:noInline')
  static OrgNode getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<OrgNode>(OrgNode.$_createMessage);
  static OrgNode? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get code => $_getSZ(0);
  @$pb.TagNumber(1)
  set code($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasCode() => $_has(0);
  @$pb.TagNumber(1)
  void clearCode() => $_clearField(1);

  @$pb.TagNumber(2)
  OrgNode get parent => $_getN(1);
  @$pb.TagNumber(2)
  set parent(OrgNode value) => $_setField(2, value);
  @$pb.TagNumber(2)
  $core.bool hasParent() => $_has(1);
  @$pb.TagNumber(2)
  void clearParent() => $_clearField(2);
  @$pb.TagNumber(2)
  OrgNode ensureParent() => $_ensure(1);

  @$pb.TagNumber(3)
  $pb.PbList<OrgNode> get children => $_getList(2);
}

/// Message without rules — verifies emit_empty=true vs emit_empty=false.
class AuditMarker extends $pb.GeneratedMessage {
  factory AuditMarker({
    $core.String? traceId,
  }) {
    final result = AuditMarker._();
    if (traceId != null) result.traceId = traceId;
    return result;
  }

  AuditMarker._();

  factory AuditMarker.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AuditMarker()..mergeFromBuffer(data, registry);
  factory AuditMarker.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      AuditMarker()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'AuditMarker',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'orders.v1'),
      createEmptyInstance: AuditMarker.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'traceId')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AuditMarker clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  AuditMarker copyWith(void Function(AuditMarker) updates) =>
      super.copyWith((message) => updates(message as AuditMarker))
          as AuditMarker;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use AuditMarker() / AuditMarker.new instead')
  static AuditMarker create() => AuditMarker._();
  static $pb.GeneratedMessage $_createMessage() => AuditMarker._();
  @$core.override
  AuditMarker createEmptyInstance() => AuditMarker._();
  @$core.pragma('dart2js:noInline')
  static AuditMarker getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<AuditMarker>(
          AuditMarker.$_createMessage);
  static AuditMarker? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get traceId => $_getSZ(0);
  @$pb.TagNumber(1)
  set traceId($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasTraceId() => $_has(0);
  @$pb.TagNumber(1)
  void clearTraceId() => $_clearField(1);
}

const $core.bool _omitFieldNames =
    $core.bool.fromEnvironment('protobuf.omit_field_names');
const $core.bool _omitMessageNames =
    $core.bool.fromEnvironment('protobuf.omit_message_names');
