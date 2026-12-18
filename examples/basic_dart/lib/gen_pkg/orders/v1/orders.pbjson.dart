// This is a generated file - do not edit.
//
// Generated from orders/v1/orders.proto.

// @dart = 3.3

// ignore_for_file: annotate_overrides, camel_case_types, comment_references
// ignore_for_file: constant_identifier_names
// ignore_for_file: curly_braces_in_flow_control_structures
// ignore_for_file: deprecated_member_use_from_same_package, library_prefixes
// ignore_for_file: non_constant_identifier_names, prefer_relative_imports
// ignore_for_file: unused_import

import 'dart:convert' as $convert;
import 'dart:core' as $core;
import 'dart:typed_data' as $typed_data;

@$core.Deprecated('Use orderStatusDescriptor instead')
const OrderStatus$json = {
  '1': 'OrderStatus',
  '2': [
    {'1': 'ORDER_STATUS_UNSPECIFIED', '2': 0},
    {'1': 'ORDER_STATUS_PENDING', '2': 1},
    {'1': 'ORDER_STATUS_CONFIRMED', '2': 2},
  ],
};

/// Descriptor for `OrderStatus`. Decode as a `google.protobuf.EnumDescriptorProto`.
final $typed_data.Uint8List orderStatusDescriptor = $convert.base64Decode(
    'CgtPcmRlclN0YXR1cxIcChhPUkRFUl9TVEFUVVNfVU5TUEVDSUZJRUQQABIYChRPUkRFUl9TVE'
    'FUVVNfUEVORElORxABEhoKFk9SREVSX1NUQVRVU19DT05GSVJNRUQQAg==');

@$core.Deprecated('Use shippingAddressDescriptor instead')
const ShippingAddress$json = {
  '1': 'ShippingAddress',
  '2': [
    {'1': 'city', '3': 1, '4': 1, '5': 9, '8': {}, '10': 'city'},
    {'1': 'postal_code', '3': 2, '4': 1, '5': 9, '10': 'postalCode'},
    {
      '1': 'internal_notes',
      '3': 3,
      '4': 1,
      '5': 9,
      '8': {},
      '10': 'internalNotes'
    },
  ],
};

/// Descriptor for `ShippingAddress`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List shippingAddressDescriptor = $convert.base64Decode(
    'Cg9TaGlwcGluZ0FkZHJlc3MSNAoEY2l0eRgBIAEoCUIgmvYsHAgBKhFTSElQX0NJVFlfSU5WQU'
    'xJRIoCBBgCIEBSBGNpdHkSHwoLcG9zdGFsX2NvZGUYAiABKAlSCnBvc3RhbENvZGUSMgoOaW50'
    'ZXJuYWxfbm90ZXMYAyABKAlCC5r2LAcIAYoCAhgDUg1pbnRlcm5hbE5vdGVz');

@$core.Deprecated('Use createOrderRequestDescriptor instead')
const CreateOrderRequest$json = {
  '1': 'CreateOrderRequest',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '8': {}, '10': 'id'},
    {
      '1': 'customer_email',
      '3': 2,
      '4': 1,
      '5': 9,
      '8': {},
      '10': 'customerEmail'
    },
    {'1': 'total_cents', '3': 3, '4': 1, '5': 3, '8': {}, '10': 'totalCents'},
    {
      '1': 'status',
      '3': 4,
      '4': 1,
      '5': 14,
      '6': '.orders.v1.OrderStatus',
      '8': {},
      '10': 'status'
    },
    {
      '1': 'shipping',
      '3': 5,
      '4': 1,
      '5': 11,
      '6': '.orders.v1.ShippingAddress',
      '8': {},
      '10': 'shipping'
    },
    {'1': 'promo_code', '3': 6, '4': 1, '5': 9, '8': {}, '10': 'promoCode'},
    {
      '1': 'created_at',
      '3': 7,
      '4': 1,
      '5': 11,
      '6': '.google.protobuf.Timestamp',
      '10': 'createdAt'
    },
    {
      '1': 'deliver_by',
      '3': 8,
      '4': 1,
      '5': 11,
      '6': '.google.protobuf.Timestamp',
      '10': 'deliverBy'
    },
    {
      '1': 'expires_at',
      '3': 9,
      '4': 1,
      '5': 11,
      '6': '.google.protobuf.Timestamp',
      '8': {},
      '10': 'expiresAt'
    },
    {
      '1': 'update_mask',
      '3': 10,
      '4': 1,
      '5': 11,
      '6': '.google.protobuf.FieldMask',
      '10': 'updateMask'
    },
  ],
  '7': {},
};

/// Descriptor for `CreateOrderRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List createOrderRequestDescriptor = $convert.base64Decode(
    'ChJDcmVhdGVPcmRlclJlcXVlc3QSLwoCaWQYASABKAlCH5r2LBsIASoKSURfSU5WQUxJRFIFcG'
    'F0Y2iKAgO4AQFSAmlkEnoKDmN1c3RvbWVyX2VtYWlsGAIgASgJQlOa9ixPCAEqFkNVU1RPTUVS'
    'X0VNQUlMX0lOVkFMSUQ6JlByb3ZpZGUgYSB2YWxpZCBjdXN0b21lciBlbWFpbCBhZGRyZXNzUg'
    'ZjcmVhdGWKAgJ4AVINY3VzdG9tZXJFbWFpbBJDCgt0b3RhbF9jZW50cxgDIAEoA0IimvYsHioS'
    'VE9UQUxfT1VUX09GX1JBTkdFugEHGICt4gQgAFIKdG90YWxDZW50cxI8CgZzdGF0dXMYBCABKA'
    '4yFi5vcmRlcnMudjEuT3JkZXJTdGF0dXNCDJr2LAiaAgUQASIBAFIGc3RhdHVzEkwKCHNoaXBw'
    'aW5nGAUgASgLMhoub3JkZXJzLnYxLlNoaXBwaW5nQWRkcmVzc0IUmvYsEEoOaW50ZXJuYWxfbm'
    '90ZXNSCHNoaXBwaW5nEk8KCnByb21vX2NvZGUYBiABKAlCMJr2LCwQASoRUFJPTU9fQ09ERV9T'
    'SEFET1dgAYoCEkIQXlBST01PLVswLTldezR9JFIJcHJvbW9Db2RlEjkKCmNyZWF0ZWRfYXQYBy'
    'ABKAsyGi5nb29nbGUucHJvdG9idWYuVGltZXN0YW1wUgljcmVhdGVkQXQSOQoKZGVsaXZlcl9i'
    'eRgIIAEoCzIaLmdvb2dsZS5wcm90b2J1Zi5UaW1lc3RhbXBSCWRlbGl2ZXJCeRJTCgpleHBpcm'
    'VzX2F0GAkgASgLMhouZ29vZ2xlLnByb3RvYnVmLlRpbWVzdGFtcEIYmvYsFCoNT1JERVJfRVhQ'
    'SVJFRMICAjgBUglleHBpcmVzQXQSOwoLdXBkYXRlX21hc2sYCiABKAsyGi5nb29nbGUucHJvdG'
    '9idWYuRmllbGRNYXNrUgp1cGRhdGVNYXNrOoUCkvYsgAIKqgEKFW9yZGVyLmRlbGl2ZXJ5X3dp'
    'bmRvdxIXREVMSVZFUllfV0lORE9XX0lOVkFMSUQaI2RlbGl2ZXJfYnkgbXVzdCBiZSBhZnRlci'
    'BjcmVhdGVkX2F0IlMhaGFzKHRoaXMuZGVsaXZlcl9ieSkgfHwgIWhhcyh0aGlzLmNyZWF0ZWRf'
    'YXQpIHx8IHRoaXMuZGVsaXZlcl9ieSA+IHRoaXMuY3JlYXRlZF9hdCI8ChRzaGlwcGluZy5wb3'
    'N0YWxfY29kZRIkKhNTSElQX1BPU1RBTF9JTlZBTElEigIMQgpeWzAtOV17NX0kKgt1cGRhdGVf'
    'bWFzazIGY3JlYXRl');

@$core.Deprecated('Use bufProfileDescriptor instead')
const BufProfile$json = {
  '1': 'BufProfile',
  '2': [
    {'1': 'handle', '3': 1, '4': 1, '5': 9, '8': {}, '10': 'handle'},
    {'1': 'email', '3': 2, '4': 1, '5': 9, '8': {}, '10': 'email'},
    {'1': 'tags', '3': 3, '4': 3, '5': 9, '8': {}, '10': 'tags'},
  ],
  '7': {},
};

/// Descriptor for `BufProfile`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List bufProfileDescriptor = $convert.base64Decode(
    'CgpCdWZQcm9maWxlEi8KBmhhbmRsZRgBIAEoCUIXukgUchIQAxggMgxeW2EtejAtOV9dKyRSBm'
    'hhbmRsZRIdCgVlbWFpbBgCIAEoCUIHukgEcgJgAVIFZW1haWwSJAoEdGFncxgDIAMoCUIQukgN'
    'kgEKEAQYASIEcgIQAlIEdGFnczpdukhaGlgKHHByb2ZpbGUuaGFuZGxlX21hdGNoZXNfZW1haW'
    'wSHWhhbmRsZSBtdXN0IGRpZmZlciBmcm9tIGVtYWlsGhl0aGlzLmhhbmRsZSAhPSB0aGlzLmVt'
    'YWls');

@$core.Deprecated('Use legacyPaymentDescriptor instead')
const LegacyPayment$json = {
  '1': 'LegacyPayment',
  '2': [
    {'1': 'currency', '3': 1, '4': 1, '5': 9, '8': {}, '10': 'currency'},
    {'1': 'amount_cents', '3': 2, '4': 1, '5': 3, '8': {}, '10': 'amountCents'},
  ],
};

/// Descriptor for `LegacyPayment`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List legacyPaymentDescriptor = $convert.base64Decode(
    'Cg1MZWdhY3lQYXltZW50EjAKCGN1cnJlbmN5GAEgASgJQhT6QhFyD1IDVVNEUgNFVVJSA0dCUF'
    'IIY3VycmVuY3kSKgoMYW1vdW50X2NlbnRzGAIgASgDQgf6QgQiAiAAUgthbW91bnRDZW50cw==');

@$core.Deprecated('Use orgNodeDescriptor instead')
const OrgNode$json = {
  '1': 'OrgNode',
  '2': [
    {'1': 'code', '3': 1, '4': 1, '5': 9, '8': {}, '10': 'code'},
    {
      '1': 'parent',
      '3': 2,
      '4': 1,
      '5': 11,
      '6': '.orders.v1.OrgNode',
      '10': 'parent'
    },
    {
      '1': 'children',
      '3': 3,
      '4': 3,
      '5': 11,
      '6': '.orders.v1.OrgNode',
      '10': 'children'
    },
  ],
};

/// Descriptor for `OrgNode`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List orgNodeDescriptor = $convert.base64Decode(
    'CgdPcmdOb2RlEj0KBGNvZGUYASABKAlCKZr2LCUIASoQT1JHX0NPREVfSU5WQUxJRIoCDkIMXl'
    'tBLVpdezIsOH0kUgRjb2RlEioKBnBhcmVudBgCIAEoCzISLm9yZGVycy52MS5PcmdOb2RlUgZw'
    'YXJlbnQSLgoIY2hpbGRyZW4YAyADKAsyEi5vcmRlcnMudjEuT3JnTm9kZVIIY2hpbGRyZW4=');

@$core.Deprecated('Use auditMarkerDescriptor instead')
const AuditMarker$json = {
  '1': 'AuditMarker',
  '2': [
    {'1': 'trace_id', '3': 1, '4': 1, '5': 9, '10': 'traceId'},
  ],
};

/// Descriptor for `AuditMarker`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List auditMarkerDescriptor = $convert
    .base64Decode('CgtBdWRpdE1hcmtlchIZCgh0cmFjZV9pZBgBIAEoCVIHdHJhY2VJZA==');
