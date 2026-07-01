/*
 * ColdChain — ESP32 + DS18B20 temperature probe -> backend ingest API.
 *
 * Reads a DS18B20 digital temperature probe and POSTs each reading to the
 * cold-chain backend, which stores it off-chain and anchors batch hashes +
 * breach events on Hyperledger Fabric.
 *
 * ---- Wiring (DS18B20 digital probe) ----
 *   DS18B20 VDD (red)    -> 3V3
 *   DS18B20 GND (black)  -> GND
 *   DS18B20 DATA (yellow)-> GPIO 4
 *   4.7 kΩ resistor between DATA and 3V3 (pull-up, REQUIRED)
 *
 * ---- Arduino IDE setup ----
 *   Boards Manager : "esp32 by Espressif Systems"
 *   Board          : your ESP32 dev board (e.g. "ESP32 Dev Module")
 *   Libraries      : "OneWire" + "DallasTemperature" (by Miles Burton)
 *
 * ---- Configure below ----
 *   WiFi credentials, BACKEND_URL (your computer's LAN IP, NOT localhost),
 *   DEVICE_TOKEN (must match backend DEVICE_TOKEN), and SHIPMENT_ID.
 */

#include <WiFi.h>
#include <HTTPClient.h>
#include <OneWire.h>
#include <DallasTemperature.h>

// ======== CONFIG — EDIT THESE ========
const char* WIFI_SSID     = "YOUR_WIFI_SSID";
const char* WIFI_PASSWORD = "YOUR_WIFI_PASSWORD";

// Backend ingest endpoint. Use the LAN IP of the machine running the backend.
// e.g. "http://192.168.1.50:8080/api/readings"
const char* BACKEND_URL   = "http://192.168.1.50:8080/api/readings";
const char* DEVICE_TOKEN  = "dev-device-token";   // must match backend DEVICE_TOKEN
const char* SHIPMENT_ID   = "SHP-001";
const char* DEVICE_ID     = "esp32-probe-01";

const int   READ_INTERVAL_MS = 5000;              // how often to sample
const int   ONE_WIRE_PIN     = 4;                 // DS18B20 DATA pin
// =====================================

OneWire oneWire(ONE_WIRE_PIN);
DallasTemperature sensors(&oneWire);

void connectWiFi() {
  Serial.printf("Connecting to WiFi '%s'", WIFI_SSID);
  WiFi.mode(WIFI_STA);
  WiFi.begin(WIFI_SSID, WIFI_PASSWORD);
  while (WiFi.status() != WL_CONNECTED) {
    delay(500);
    Serial.print(".");
  }
  Serial.printf("\nConnected. IP: %s\n", WiFi.localIP().toString().c_str());
}

void setup() {
  Serial.begin(115200);
  delay(200);
  sensors.begin();
  connectWiFi();
  Serial.printf("DS18B20 devices found: %d\n", sensors.getDeviceCount());
}

bool postReading(float tempC) {
  if (WiFi.status() != WL_CONNECTED) {
    connectWiFi();
  }
  HTTPClient http;
  http.begin(BACKEND_URL);
  http.addHeader("Content-Type", "application/json");
  http.addHeader("X-Device-Token", DEVICE_TOKEN);

  // NOTE (oracle gap): in production, sign this payload with a per-device key in
  // a secure element so the chain can prove the reading came from THIS device,
  // unaltered. Prototype sends it in clear with a shared token.
  String body = String("{\"shipmentId\":\"") + SHIPMENT_ID +
                "\",\"deviceId\":\"" + DEVICE_ID +
                "\",\"tempC\":" + String(tempC, 2) + "}";

  int code = http.POST(body);
  if (code > 0) {
    Serial.printf("POST %s -> HTTP %d  %s\n", BACKEND_URL, code, body.c_str());
  } else {
    Serial.printf("POST failed: %s\n", http.errorToString(code).c_str());
  }
  http.end();
  return code > 0 && code < 300;
}

void loop() {
  sensors.requestTemperatures();
  float tempC = sensors.getTempCByIndex(0);

  if (tempC == DEVICE_DISCONNECTED_C || tempC < -100) {
    Serial.println("ERROR: DS18B20 not responding (check wiring + 4.7k pull-up).");
  } else {
    Serial.printf("Temp: %.2f C\n", tempC);
    postReading(tempC);
  }
  delay(READ_INTERVAL_MS);
}
