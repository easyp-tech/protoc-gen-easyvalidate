// This is a generated file - do not edit.
//
// Generated from bench/v1/bench.proto.

// @dart = 3.3

// ignore_for_file: annotate_overrides, camel_case_types, comment_references
// ignore_for_file: constant_identifier_names
// ignore_for_file: curly_braces_in_flow_control_structures
// ignore_for_file: deprecated_member_use_from_same_package, library_prefixes
// ignore_for_file: non_constant_identifier_names, prefer_relative_imports

import 'dart:core' as $core;

import 'package:fixnum/fixnum.dart' as $fixnum;
import 'package:protobuf/protobuf.dart' as $pb;
import 'package:protobuf/well_known_types/google/protobuf/timestamp.pb.dart'
    as $0;

import 'bench.pbenum.dart';

export 'package:protobuf/protobuf.dart' show GeneratedMessageGenericExtensions;

export 'bench.pbenum.dart';

/// Scenario 1: Small 5-field request message (common RPC hot path).
class SmallUser extends $pb.GeneratedMessage {
  factory SmallUser({
    $core.String? id,
    $core.String? email,
    $core.String? name,
    $core.int? age,
    Role? role,
  }) {
    final result = SmallUser._();
    if (id != null) result.id = id;
    if (email != null) result.email = email;
    if (name != null) result.name = name;
    if (age != null) result.age = age;
    if (role != null) result.role = role;
    return result;
  }

  SmallUser._();

  factory SmallUser.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SmallUser()..mergeFromBuffer(data, registry);
  factory SmallUser.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SmallUser()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'SmallUser',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'bench.v1'),
      createEmptyInstance: SmallUser.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..aOS(2, _omitFieldNames ? '' : 'email')
    ..aOS(3, _omitFieldNames ? '' : 'name')
    ..aI(4, _omitFieldNames ? '' : 'age')
    ..aE<Role>(5, _omitFieldNames ? '' : 'role', enumValues: Role.values)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SmallUser clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SmallUser copyWith(void Function(SmallUser) updates) =>
      super.copyWith((message) => updates(message as SmallUser)) as SmallUser;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use SmallUser() / SmallUser.new instead')
  static SmallUser create() => SmallUser._();
  static $pb.GeneratedMessage $_createMessage() => SmallUser._();
  @$core.override
  SmallUser createEmptyInstance() => SmallUser._();
  @$core.pragma('dart2js:noInline')
  static SmallUser getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<SmallUser>(SmallUser.$_createMessage);
  static SmallUser? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get email => $_getSZ(1);
  @$pb.TagNumber(2)
  set email($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasEmail() => $_has(1);
  @$pb.TagNumber(2)
  void clearEmail() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get name => $_getSZ(2);
  @$pb.TagNumber(3)
  set name($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasName() => $_has(2);
  @$pb.TagNumber(3)
  void clearName() => $_clearField(3);

  @$pb.TagNumber(4)
  $core.int get age => $_getIZ(3);
  @$pb.TagNumber(4)
  set age($core.int value) => $_setSignedInt32(3, value);
  @$pb.TagNumber(4)
  $core.bool hasAge() => $_has(3);
  @$pb.TagNumber(4)
  void clearAge() => $_clearField(4);

  @$pb.TagNumber(5)
  Role get role => $_getN(4);
  @$pb.TagNumber(5)
  set role(Role value) => $_setField(5, value);
  @$pb.TagNumber(5)
  $core.bool hasRole() => $_has(4);
  @$pb.TagNumber(5)
  void clearRole() => $_clearField(5);
}

/// Scenario 2: Large nested payload (protovalidate#286 — 1,000+ repeated nested items).
class OrderItem extends $pb.GeneratedMessage {
  factory OrderItem({
    $core.String? itemId,
    $core.String? sku,
    $fixnum.Int64? priceCents,
    $core.int? quantity,
    $core.Iterable<$core.String>? tags,
  }) {
    final result = OrderItem._();
    if (itemId != null) result.itemId = itemId;
    if (sku != null) result.sku = sku;
    if (priceCents != null) result.priceCents = priceCents;
    if (quantity != null) result.quantity = quantity;
    if (tags != null) result.tags.addAll(tags);
    return result;
  }

  OrderItem._();

  factory OrderItem.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      OrderItem()..mergeFromBuffer(data, registry);
  factory OrderItem.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      OrderItem()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'OrderItem',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'bench.v1'),
      createEmptyInstance: OrderItem.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'itemId')
    ..aOS(2, _omitFieldNames ? '' : 'sku')
    ..aInt64(3, _omitFieldNames ? '' : 'priceCents')
    ..aI(4, _omitFieldNames ? '' : 'quantity')
    ..pPS(5, _omitFieldNames ? '' : 'tags')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  OrderItem clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  OrderItem copyWith(void Function(OrderItem) updates) =>
      super.copyWith((message) => updates(message as OrderItem)) as OrderItem;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use OrderItem() / OrderItem.new instead')
  static OrderItem create() => OrderItem._();
  static $pb.GeneratedMessage $_createMessage() => OrderItem._();
  @$core.override
  OrderItem createEmptyInstance() => OrderItem._();
  @$core.pragma('dart2js:noInline')
  static OrderItem getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<OrderItem>(OrderItem.$_createMessage);
  static OrderItem? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get itemId => $_getSZ(0);
  @$pb.TagNumber(1)
  set itemId($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasItemId() => $_has(0);
  @$pb.TagNumber(1)
  void clearItemId() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get sku => $_getSZ(1);
  @$pb.TagNumber(2)
  set sku($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasSku() => $_has(1);
  @$pb.TagNumber(2)
  void clearSku() => $_clearField(2);

  @$pb.TagNumber(3)
  $fixnum.Int64 get priceCents => $_getI64(2);
  @$pb.TagNumber(3)
  set priceCents($fixnum.Int64 value) => $_setInt64(2, value);
  @$pb.TagNumber(3)
  $core.bool hasPriceCents() => $_has(2);
  @$pb.TagNumber(3)
  void clearPriceCents() => $_clearField(3);

  @$pb.TagNumber(4)
  $core.int get quantity => $_getIZ(3);
  @$pb.TagNumber(4)
  set quantity($core.int value) => $_setSignedInt32(3, value);
  @$pb.TagNumber(4)
  $core.bool hasQuantity() => $_has(3);
  @$pb.TagNumber(4)
  void clearQuantity() => $_clearField(4);

  @$pb.TagNumber(5)
  $pb.PbList<$core.String> get tags => $_getList(4);
}

class LargeBatch extends $pb.GeneratedMessage {
  factory LargeBatch({
    $core.String? batchId,
    $core.String? customerEmail,
    $core.Iterable<OrderItem>? items,
  }) {
    final result = LargeBatch._();
    if (batchId != null) result.batchId = batchId;
    if (customerEmail != null) result.customerEmail = customerEmail;
    if (items != null) result.items.addAll(items);
    return result;
  }

  LargeBatch._();

  factory LargeBatch.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      LargeBatch()..mergeFromBuffer(data, registry);
  factory LargeBatch.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      LargeBatch()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'LargeBatch',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'bench.v1'),
      createEmptyInstance: LargeBatch.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'batchId')
    ..aOS(2, _omitFieldNames ? '' : 'customerEmail')
    ..pPM<OrderItem>(3, _omitFieldNames ? '' : 'items',
        subBuilder: OrderItem.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  LargeBatch clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  LargeBatch copyWith(void Function(LargeBatch) updates) =>
      super.copyWith((message) => updates(message as LargeBatch)) as LargeBatch;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use LargeBatch() / LargeBatch.new instead')
  static LargeBatch create() => LargeBatch._();
  static $pb.GeneratedMessage $_createMessage() => LargeBatch._();
  @$core.override
  LargeBatch createEmptyInstance() => LargeBatch._();
  @$core.pragma('dart2js:noInline')
  static LargeBatch getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<LargeBatch>(LargeBatch.$_createMessage);
  static LargeBatch? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get batchId => $_getSZ(0);
  @$pb.TagNumber(1)
  set batchId($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasBatchId() => $_has(0);
  @$pb.TagNumber(1)
  void clearBatchId() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get customerEmail => $_getSZ(1);
  @$pb.TagNumber(2)
  set customerEmail($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasCustomerEmail() => $_has(1);
  @$pb.TagNumber(2)
  void clearCustomerEmail() => $_clearField(2);

  @$pb.TagNumber(3)
  $pb.PbList<OrderItem> get items => $_getList(2);
}

/// Scenario 3: Custom CEL expressions (protovalidate#347 — cross-field + comprehension).
class CustomCELOrder extends $pb.GeneratedMessage {
  factory CustomCELOrder({
    $0.Timestamp? createdAt,
    $0.Timestamp? deliverBy,
    $fixnum.Int64? subtotalCents,
    $fixnum.Int64? discountCents,
    $core.Iterable<$core.int>? scores,
  }) {
    final result = CustomCELOrder._();
    if (createdAt != null) result.createdAt = createdAt;
    if (deliverBy != null) result.deliverBy = deliverBy;
    if (subtotalCents != null) result.subtotalCents = subtotalCents;
    if (discountCents != null) result.discountCents = discountCents;
    if (scores != null) result.scores.addAll(scores);
    return result;
  }

  CustomCELOrder._();

  factory CustomCELOrder.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      CustomCELOrder()..mergeFromBuffer(data, registry);
  factory CustomCELOrder.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      CustomCELOrder()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'CustomCELOrder',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'bench.v1'),
      createEmptyInstance: CustomCELOrder.$_createMessage)
    ..aOM<$0.Timestamp>(1, _omitFieldNames ? '' : 'createdAt',
        subBuilder: $0.Timestamp.$_createMessage)
    ..aOM<$0.Timestamp>(2, _omitFieldNames ? '' : 'deliverBy',
        subBuilder: $0.Timestamp.$_createMessage)
    ..aInt64(3, _omitFieldNames ? '' : 'subtotalCents')
    ..aInt64(4, _omitFieldNames ? '' : 'discountCents')
    ..p<$core.int>(5, _omitFieldNames ? '' : 'scores', $pb.PbFieldType.K3)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  CustomCELOrder clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  CustomCELOrder copyWith(void Function(CustomCELOrder) updates) =>
      super.copyWith((message) => updates(message as CustomCELOrder))
          as CustomCELOrder;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use CustomCELOrder() / CustomCELOrder.new instead')
  static CustomCELOrder create() => CustomCELOrder._();
  static $pb.GeneratedMessage $_createMessage() => CustomCELOrder._();
  @$core.override
  CustomCELOrder createEmptyInstance() => CustomCELOrder._();
  @$core.pragma('dart2js:noInline')
  static CustomCELOrder getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<CustomCELOrder>(
          CustomCELOrder.$_createMessage);
  static CustomCELOrder? _defaultInstance;

  @$pb.TagNumber(1)
  $0.Timestamp get createdAt => $_getN(0);
  @$pb.TagNumber(1)
  set createdAt($0.Timestamp value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasCreatedAt() => $_has(0);
  @$pb.TagNumber(1)
  void clearCreatedAt() => $_clearField(1);
  @$pb.TagNumber(1)
  $0.Timestamp ensureCreatedAt() => $_ensure(0);

  @$pb.TagNumber(2)
  $0.Timestamp get deliverBy => $_getN(1);
  @$pb.TagNumber(2)
  set deliverBy($0.Timestamp value) => $_setField(2, value);
  @$pb.TagNumber(2)
  $core.bool hasDeliverBy() => $_has(1);
  @$pb.TagNumber(2)
  void clearDeliverBy() => $_clearField(2);
  @$pb.TagNumber(2)
  $0.Timestamp ensureDeliverBy() => $_ensure(1);

  @$pb.TagNumber(3)
  $fixnum.Int64 get subtotalCents => $_getI64(2);
  @$pb.TagNumber(3)
  set subtotalCents($fixnum.Int64 value) => $_setInt64(2, value);
  @$pb.TagNumber(3)
  $core.bool hasSubtotalCents() => $_has(2);
  @$pb.TagNumber(3)
  void clearSubtotalCents() => $_clearField(3);

  @$pb.TagNumber(4)
  $fixnum.Int64 get discountCents => $_getI64(3);
  @$pb.TagNumber(4)
  set discountCents($fixnum.Int64 value) => $_setInt64(3, value);
  @$pb.TagNumber(4)
  $core.bool hasDiscountCents() => $_has(3);
  @$pb.TagNumber(4)
  void clearDiscountCents() => $_clearField(4);

  @$pb.TagNumber(5)
  $pb.PbList<$core.int> get scores => $_getList(4);
}

/// Scenario 4: Numeric bulk array (protovalidate-cc#153 — 10,000 finite doubles).
class NumericBulk extends $pb.GeneratedMessage {
  factory NumericBulk({
    $core.Iterable<$core.double>? values,
  }) {
    final result = NumericBulk._();
    if (values != null) result.values.addAll(values);
    return result;
  }

  NumericBulk._();

  factory NumericBulk.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      NumericBulk()..mergeFromBuffer(data, registry);
  factory NumericBulk.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      NumericBulk()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'NumericBulk',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'bench.v1'),
      createEmptyInstance: NumericBulk.$_createMessage)
    ..p<$core.double>(1, _omitFieldNames ? '' : 'values', $pb.PbFieldType.KD)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  NumericBulk clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  NumericBulk copyWith(void Function(NumericBulk) updates) =>
      super.copyWith((message) => updates(message as NumericBulk))
          as NumericBulk;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use NumericBulk() / NumericBulk.new instead')
  static NumericBulk create() => NumericBulk._();
  static $pb.GeneratedMessage $_createMessage() => NumericBulk._();
  @$core.override
  NumericBulk createEmptyInstance() => NumericBulk._();
  @$core.pragma('dart2js:noInline')
  static NumericBulk getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<NumericBulk>(
          NumericBulk.$_createMessage);
  static NumericBulk? _defaultInstance;

  @$pb.TagNumber(1)
  $pb.PbList<$core.double> get values => $_getList(0);
}

const $core.bool _omitFieldNames =
    $core.bool.fromEnvironment('protobuf.omit_field_names');
const $core.bool _omitMessageNames =
    $core.bool.fromEnvironment('protobuf.omit_message_names');
