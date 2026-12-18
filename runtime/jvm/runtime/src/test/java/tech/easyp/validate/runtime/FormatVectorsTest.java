package tech.easyp.validate.runtime;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

import com.google.gson.Gson;
import com.google.gson.annotations.SerializedName;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.function.Predicate;
import org.junit.jupiter.api.Test;

/**
 * Verifies 100% parity of all 25 JVM format validators and UTF-8 counters against the shared
 * {@code runtime/spec/format_vectors.json} specification (665 vectors).
 */
final class FormatVectorsTest {

    private static final class FormatVectorsSpec {
        int version;
        Map<String, List<FormatVector>> validators;

        @SerializedName("utf8_counts")
        List<Utf8CountVector> utf8Counts;
    }

    private static final class FormatVector {
        String input;
        boolean valid;
        String note;
    }

    private static final class Utf8CountVector {
        String input;

        @SerializedName("code_points")
        long codePoints;

        long bytes;
        String note;
    }

    private static FormatVectorsSpec loadSpec() throws IOException {
        String prop = System.getProperty("easyvalidate.formatVectorsPath");
        Path path =
                prop != null && !prop.isEmpty()
                        ? Path.of(prop)
                        : Path.of("..", "..", "spec", "format_vectors.json");
        String raw = Files.readString(path, StandardCharsets.UTF_8);
        FormatVectorsSpec spec = new Gson().fromJson(raw, FormatVectorsSpec.class);
        assertNotNull(spec, "parsed format_vectors.json");
        assertEquals(1, spec.version, "format_vectors.json version");
        return spec;
    }

    private static Map<String, Predicate<String>> dispatchTable() {
        Map<String, Predicate<String>> map = new LinkedHashMap<>();
        map.put("address", FormatValidators::isAddress);
        map.put("email", FormatValidators::isEmail);
        map.put("host_and_port_optional", s -> FormatValidators.isHostAndPort(s, false));
        map.put("host_and_port_required", s -> FormatValidators.isHostAndPort(s, true));
        map.put("hostname", FormatValidators::isHostname);
        map.put("http_header_name_loose", s -> FormatValidators.isHttpHeaderName(s, false));
        map.put("http_header_name_strict", s -> FormatValidators.isHttpHeaderName(s, true));
        map.put("http_header_value_loose", s -> FormatValidators.isHttpHeaderValue(s, false));
        map.put("http_header_value_strict", s -> FormatValidators.isHttpHeaderValue(s, true));
        map.put("ip", FormatValidators::isIp);
        map.put("ip_prefix", FormatValidators::isIpPrefix);
        map.put("ip_with_prefixlen", FormatValidators::isIpWithPrefixLen);
        map.put("ipv4", FormatValidators::isIpv4);
        map.put("ipv4_prefix", FormatValidators::isIpv4Prefix);
        map.put("ipv4_with_prefixlen", FormatValidators::isIpv4WithPrefixLen);
        map.put("ipv6", FormatValidators::isIpv6);
        map.put("ipv6_prefix", FormatValidators::isIpv6Prefix);
        map.put("ipv6_with_prefixlen", FormatValidators::isIpv6WithPrefixLen);
        map.put("protobuf_dot_fqn", FormatValidators::isProtobufDotFqn);
        map.put("protobuf_fqn", FormatValidators::isProtobufFqn);
        map.put("tuuid", FormatValidators::isTuuid);
        map.put("ulid", FormatValidators::isUlid);
        map.put("uri", FormatValidators::isUri);
        map.put("uri_ref", FormatValidators::isUriRef);
        map.put("uuid", FormatValidators::isUuid);
        return map;
    }

    @Test
    void allFormatVectorsMatchSpec() throws IOException {
        FormatVectorsSpec spec = loadSpec();
        Map<String, Predicate<String>> dispatch = dispatchTable();
        assertEquals(
                dispatch.size(),
                spec.validators.size(),
                "validator group count mismatch (expected all 25 format validators)");

        int totalVectors = 0;
        for (Map.Entry<String, List<FormatVector>> entry : spec.validators.entrySet()) {
            String name = entry.getKey();
            Predicate<String> fn = dispatch.get(name);
            assertNotNull(fn, "missing JVM runtime binding for validator: " + name);
            List<FormatVector> vectors = entry.getValue();
            assertTrue(!vectors.isEmpty(), "empty vector list for: " + name);
            for (int i = 0; i < vectors.size(); i++) {
                int idx = i;
                FormatVector vec = vectors.get(i);
                boolean got = fn.test(vec.input);
                assertEquals(
                        vec.valid,
                        got,
                        () ->
                                String.format(
                                        "%s[%d](%s) [%s]: got %s, want %s",
                                        name, idx, vec.input, vec.note, got, vec.valid));
                totalVectors++;
            }
        }
        assertEquals(650, totalVectors, "expected 650 format validator vectors");
    }

    @Test
    void ipHelperParityMatchesSpec() throws IOException {
        FormatVectorsSpec spec = loadSpec();
        Map<String, Predicate<String>> helpers = new LinkedHashMap<>();
        helpers.put("ip", s -> FormatValidators.isIpVersion(s, 0L));
        helpers.put("ipv4", s -> FormatValidators.isIpVersion(s, 4L));
        helpers.put("ipv6", s -> FormatValidators.isIpVersion(s, 6L));
        helpers.put("ip_prefix", s -> FormatValidators.isIpPrefixCheck(s, 0L, true));
        helpers.put("ipv4_prefix", s -> FormatValidators.isIpPrefixCheck(s, 4L, true));
        helpers.put("ipv6_prefix", s -> FormatValidators.isIpPrefixCheck(s, 6L, true));
        helpers.put("ip_with_prefixlen", s -> FormatValidators.isIpPrefixCheck(s, 0L, false));
        helpers.put("ipv4_with_prefixlen", s -> FormatValidators.isIpPrefixCheck(s, 4L, false));
        helpers.put("ipv6_with_prefixlen", s -> FormatValidators.isIpPrefixCheck(s, 6L, false));

        for (Map.Entry<String, Predicate<String>> entry : helpers.entrySet()) {
            List<FormatVector> vectors = spec.validators.get(entry.getKey());
            assertNotNull(vectors, "missing spec group: " + entry.getKey());
            for (int i = 0; i < vectors.size(); i++) {
                int idx = i;
                FormatVector vec = vectors.get(i);
                boolean got = entry.getValue().test(vec.input);
                assertEquals(
                        vec.valid,
                        got,
                        () ->
                                String.format(
                                        "helper %s[%d](%s) [%s]",
                                        entry.getKey(), idx, vec.input, vec.note));
            }
        }
    }

    @Test
    void utf8CountVectorsMatchSpec() throws IOException {
        FormatVectorsSpec spec = loadSpec();
        assertEquals(15, spec.utf8Counts.size(), "expected 15 utf8_counts vectors (665 total)");

        for (int i = 0; i < spec.utf8Counts.size(); i++) {
            Utf8CountVector vec = spec.utf8Counts.get(i);
            int idx = i;
            assertTrue(
                    FormatValidators.isValidUtf8(vec.input.getBytes(StandardCharsets.UTF_8)),
                    () -> "utf8_counts[" + idx + "] must be valid UTF-8: " + vec.note);
            assertEquals(
                    vec.codePoints,
                    FormatValidators.utf8Len(vec.input),
                    () -> "utf8Len[" + idx + "] " + vec.note);
            assertEquals(
                    vec.bytes,
                    FormatValidators.utf8ByteLen(vec.input),
                    () -> "utf8ByteLen[" + idx + "] " + vec.note);
        }
    }
}
