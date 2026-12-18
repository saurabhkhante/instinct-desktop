//go:build darwin

// One location fix from Core Location. The web view inside the app cannot ask
// macOS for location (Wails does not answer WebKit's geolocation request), so
// the app asks natively instead.
#import <CoreLocation/CoreLocation.h>
#import <Foundation/Foundation.h>

extern void instinctLocationResult(double lat, double lng, int code);

@interface InstinctLocator : NSObject <CLLocationManagerDelegate>
@property(strong) CLLocationManager *manager;
@property BOOL done;
@end

static InstinctLocator *current;

@implementation InstinctLocator
- (void)start {
  self.manager = [[CLLocationManager alloc] init];
  self.manager.delegate = self;
  self.manager.desiredAccuracy = kCLLocationAccuracyHundredMeters;
  CLAuthorizationStatus s = self.manager.authorizationStatus;
  if (s == kCLAuthorizationStatusDenied || s == kCLAuthorizationStatusRestricted) {
    [self finish:0 lng:0 code:1];
    return;
  }
  if (s == kCLAuthorizationStatusNotDetermined) {
    [self.manager requestWhenInUseAuthorization]; // answer arrives in the delegate
    return;
  }
  [self.manager requestLocation];
}
- (void)locationManagerDidChangeAuthorization:(CLLocationManager *)m {
  if (self.done) return;
  CLAuthorizationStatus s = m.authorizationStatus;
  if (s == kCLAuthorizationStatusNotDetermined) return;
  if (s == kCLAuthorizationStatusDenied || s == kCLAuthorizationStatusRestricted) {
    [self finish:0 lng:0 code:1];
    return;
  }
  [m requestLocation];
}
- (void)locationManager:(CLLocationManager *)m didUpdateLocations:(NSArray<CLLocation *> *)locs {
  CLLocation *l = locs.lastObject;
  if (l) [self finish:l.coordinate.latitude lng:l.coordinate.longitude code:0];
}
- (void)locationManager:(CLLocationManager *)m didFailWithError:(NSError *)e {
  [self finish:0 lng:0 code:(e.code == kCLErrorDenied ? 1 : 2)];
}
- (void)finish:(double)lat lng:(double)lng code:(int)code {
  if (self.done) return;
  self.done = YES;
  [self.manager stopUpdatingLocation];
  self.manager.delegate = nil;
  instinctLocationResult(lat, lng, code);
  if (current == self) current = nil;
}
@end

void instinctRequestLocation(void) {
  dispatch_async(dispatch_get_main_queue(), ^{
    if (current && !current.done) return; // one request at a time
    current = [[InstinctLocator alloc] init];
    [current start];
  });
}
