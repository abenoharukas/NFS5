import {x,y,smooth,end as routeEnd} from './route.mjs'
import {tangent} from './drive.mjs'

// Keep wheel rotation unwrapped. At race speeds it can turn more than
// a full revolution between two samples.
const continuous=['s','offset','heading','speed','steer','roll','pitch','lean','rpm','load']
export function recording(initial){
  const frames=[{...initial}]
  let next=1
  function capture(car){
    if(car.time<next/30)return
    frames.push({...car})
    next++
  }
  function review(last){
    const samples=frames.slice()
    if(last.time>samples.at(-1).time)samples.push({...last})
    function sample(time){
      let lo=0,hi=samples.length-1
      while(hi-lo>1){
        const mid=(lo+hi)>>1
        if(samples[mid].time<=time)lo=mid
        else hi=mid
      }
      const a=samples[lo],b=samples[hi]
      if(time>=b.time)return {...b}
      const f=(time-a.time)/(b.time-a.time)
      const car={...a,time}
      for(const key of continuous)car[key]+=f*(b[key]-a[key])
      return car
    }
    return {sample,duration:last.time,shots:cut(samples)}
  }
  return {capture,review}
}

const onboardSequence=['车内','车头特写','侧后特写']

function findSampleIndex(samples,goal){
  let lo=0,hi=samples.length-1
  while(hi-lo>1){
    const mid=(lo+hi)>>1
    if(samples[mid].time<=goal)lo=mid
    else hi=mid
  }
  return hi
}

function framePos(fr){
  return [x(fr.s)+fr.offset,y(fr.s),-fr.s]
}

function pointInFixedFrustum(camPos,look,vfovDeg,aspect,pt){
  let fx=look[0]-camPos[0],fy=look[1]-camPos[1],fz=look[2]-camPos[2]
  const fl=Math.hypot(fx,fy,fz)
  if(fl<1e-6)return false
  fx/=fl;fy/=fl;fz/=fl
  let rx=-fz,ry=0,rz=fx
  const rl=Math.hypot(rx,rz)
  if(rl<1e-6)return false
  rx/=rl;rz/=rl
  const ux=ry*fz-rz*fy,uy=rz*fx-rx*fz,uz=rx*fy-ry*fx
  const dx=pt[0]-camPos[0],dy=(pt[1]+.45)-camPos[1],dz=pt[2]-camPos[2]
  const depth=dx*fx+dy*fy+dz*fz
  if(depth<=.15)return false
  const tanV=Math.tan(vfovDeg*Math.PI/360)
  const tanH=tanV*aspect
  const nx=Math.abs((dx*rx+dy*ry+dz*rz)/(depth*tanH))
  const ny=Math.abs((dx*ux+dy*uy+dz*uz)/(depth*tanV))
  return nx<=1&&ny<=1
}

// Four distinct 100%-locked fixed-tripod styles rotating without back-to-back repetition:
// 0 = 正面候车 (front oncoming), 1 = 侧面横掠 (side profile), 2 = 斜前候车 (3/4 front-side), 3 = 顺向空镜 (rear fly-by)
function buildFixedCandidate(samples,passIdx,kind,sideSign,minStart){
  const pass=samples[passIdx]
  const s=pass.s
  const inGallery=s>-2315&&s<-2005
  const inVillage=s>295&&s<550
  if(inVillage&&sideSign<0)sideSign=1
  const aspect=16/9
  const endAll=samples.at(-1).time

  if(kind===0){
    const startT=pass.time-2.15
    if(startT<minStart||pass.time+.35>endAll)return null
    const appearP=framePos(samples[findSampleIndex(samples,pass.time-.42)])
    const earlyP=framePos(samples[findSampleIndex(samples,startT+1.10)])
    const lat=sideSign*(inGallery?4.05:4.50)
    const h=sideSign<0&&!inGallery?1.65:1.12
    const camPos=[x(s)+lat,y(s)+h,-s]
    const fov=23
    const lookS=s-14
    const candidates=[
      [x(lookS)-sideSign*2.8,y(lookS)+.52,-lookS],
      [x(lookS)-sideSign*4.2,y(lookS)+.52,-lookS],
      [appearP[0]-sideSign*3.4,appearP[1]+.52,appearP[2]],
      [appearP[0]+sideSign*3.4,appearP[1]+.52,appearP[2]],
      [appearP[0]-sideSign*6.0,appearP[1]+.52,appearP[2]],
      [appearP[0]+sideSign*6.0,appearP[1]+.52,appearP[2]]
    ]
    for(const look of candidates){
      if(!pointInFixedFrustum(camPos,look,fov,aspect,earlyP)&&pointInFixedFrustum(camPos,look,fov,aspect,appearP)){
        return {
          shot:{start:startT,name:'正面候车',tripod:[s,lat,h],fixed:{look,fov}},
          endT:Math.min(endAll,pass.time+.38)
        }
      }
    }
  }else if(kind===1){
    if(inGallery)return null
    const startT=pass.time-2.05
    if(startT<minStart||pass.time+.95>endAll)return null
    const inMeadow=s>1180&&s<1920
    const inAlpine=s<=-2450
    let useSide=sideSign,lat=11,h=2.35,fov=33
    if(inAlpine){
      lat=useSide*6.0;h=1.90;fov=38
    }else if(!inMeadow){
      useSide=1;lat=11.0;h=2.45
    }else{
      lat=useSide*10.4;h=2.25
    }
    const camPos=[x(s)+lat,y(s)+h,-s]
    const lookS=s-2.5
    const look=[x(lookS)-useSide*2.5,y(lookS)+.82,-lookS]
    const earlyP=framePos(samples[findSampleIndex(samples,startT+1.15)])
    const passP=framePos(samples[findSampleIndex(samples,pass.time)])
    if(!pointInFixedFrustum(camPos,look,fov,aspect,earlyP)&&pointInFixedFrustum(camPos,look,fov,aspect,passP)){
      return {
        shot:{start:startT,name:'侧面横掠',tripod:[s,lat,h],fixed:{look,fov}},
        endT:Math.min(endAll,pass.time+.95)
      }
    }
  }else if(kind===2){
    const startT=pass.time-2.15
    if(startT<minStart||pass.time+.75>endAll)return null
    let lat=sideSign<0?-5.15:5.85
    if(inGallery)lat=sideSign*4.15
    const h=inGallery?1.35:1.65
    const camPos=[x(s)+lat,y(s)+h,-s]
    const lookS=s-11
    const fov=30
    for(const crossBias of [-sideSign*4.5,-sideSign*7.5,sideSign*3.5,-sideSign*10.5]){
      const look=[x(lookS)+crossBias,y(lookS)+.78,-lookS]
      const earlyP=framePos(samples[findSampleIndex(samples,startT+1.10)])
      const appearP=framePos(samples[findSampleIndex(samples,pass.time-.28)])
      if(!pointInFixedFrustum(camPos,look,fov,aspect,earlyP)&&pointInFixedFrustum(camPos,look,fov,aspect,appearP)){
        return {
          shot:{start:startT,name:'斜前候车',tripod:[s,lat,h],fixed:{look,fov}},
          endT:Math.min(endAll,pass.time+.75)
        }
      }
    }
  }else if(kind===3){
    const startT=pass.time-2.05
    if(startT<minStart||pass.time+1.85>endAll)return null
    const lat=sideSign*4.35
    const h=!inGallery&&sideSign>0?2.15:1.55
    const camPos=[x(s)+lat,y(s)+h,-s]
    const lookAhead=inGallery?25:36
    const lookS=Math.min(routeEnd+40,s+lookAhead)
    let biasX=-lat*.25
    if(s>-220&&s<90)biasX+=5.5
    else if(s>3180&&s<3300)biasX+=4.5
    const look=[x(lookS)+biasX,y(lookS)+1.0,-lookS]
    const fov=38
    const earlyP=framePos(samples[findSampleIndex(samples,startT+1.15)])
    const afterP=framePos(samples[findSampleIndex(samples,pass.time+.45)])
    if(!pointInFixedFrustum(camPos,look,fov,aspect,earlyP)&&pointInFixedFrustum(camPos,look,fov,aspect,afterP)){
      return {
        shot:{start:startT,name:'顺向空镜',tripod:[s,lat,h],fixed:{look,fov}},
        endT:Math.min(endAll,pass.time+1.85)
      }
    }
  }
  return null
}

function cut(samples){
  if(!samples.length)return [{start:0,name:'追随'}]
  const shots=[]
  let cursor=0,onboardIdx=0,fixedRun=0,lastKind=-1,sideToggle=-1
  const cycle=[0,1,2,0,3,1,2]
  let cyclePos=0
  function fillOnboard(until){
    if(until-cursor<.45)return
    shots.push({start:cursor,name:onboardSequence[onboardIdx++%onboardSequence.length]})
    cursor=until
    fixedRun=0
    lastKind=-1
  }
  const endAll=samples.at(-1).time
  while(cursor<endAll-3.2){
    if(fixedRun>=8&&cursor+5.5<endAll){
      fillOnboard(cursor+2.3)
      continue
    }
    const targetPassT=shots.length?cursor+2.18:Math.min(endAll*.5,2.4)
    let passIdx=findSampleIndex(samples,targetPassT)
    while(passIdx<samples.length-1&&samples[passIdx].speed<6&&samples[passIdx].time<3.5)passIdx++
    if(passIdx>=samples.length-2||samples[passIdx].s>=routeEnd-5)break

    let placed=false
    for(let attempt=0;attempt<cycle.length;attempt++){
      const kind=cycle[(cyclePos+attempt)%cycle.length]
      if(kind===lastKind)continue
      for(const side of [sideToggle,-sideToggle]){
        const cand=buildFixedCandidate(samples,passIdx,kind,side,cursor-.05)
        if(cand){
          cand.shot.start=shots.length?cursor:0
          shots.push(cand.shot)
          cursor=cand.endT
          lastKind=kind
          sideToggle=-side
          cyclePos=(cyclePos+attempt+1)%cycle.length
          fixedRun++
          placed=true
          break
        }
      }
      if(placed)break
    }
    if(!placed)fillOnboard(Math.min(endAll,cursor+2.0))
  }
  const finish=samples.at(-1).finishTime
  if(finish!=null&&endAll>cursor){
    shots.push({start:cursor,name:'侧后特写'})
  }else if(!shots.length){
    shots.push({start:0,name:'追随'})
  }
  return shots
}

export const views=['自动','追随','领航','车头特写','侧后特写','俯拍','车内']
export function direct(cam,car,shot){
  const {s,offset,heading,time,speed}=car
  const cx=x(s)+offset,cz=-s,cy=y(s)
  const angle=.7*tangent(s)+.3*heading
  let fov=40,gain=1,doppler=1
  const drift=Math.sin(time*.64)
  if(shot.tripod){
    const [station,lateral,height]=shot.tripod
    const ex=x(station)+lateral,ey=y(station)+height,ez=-station
    cam.position.set(ex,ey,ez)
    const dx=ex-cx,dy=ey-(cy+.45),dz=ez-cz
    const range=Math.hypot(dx,dy,dz)
    const cutIn=smooth(shot.start,shot.start+.22,time)
    gain=cutIn*Math.min(1,.16+22/(range+14))
    if(range>.5&&speed>1){
      const vx=Math.sin(heading)*speed,vz=-Math.cos(heading)*speed
      const radial=Math.max(-48,Math.min(48,(vx*dx+vz*dz)/range))
      doppler=Math.max(.88,Math.min(1.13,343/(343-radial)))
    }
    if(shot.fixed){
      cam.lookAt(...shot.fixed.look)
      fov=shot.fixed.fov
    }else if(shot.hold){
      const pan=smooth(shot.hold.time-.10,shot.hold.time+.85,time)
      const [hx,hy,hz]=shot.hold.aim
      cam.lookAt(hx+(cx-hx)*pan,hy+(cy+.72-hy)*pan,hz+(cz-hz)*pan)
      const passFOV=Math.min(68,16+210/Math.max(range,2.5))
      fov=shot.hold.fov*(1-pan)+passFOV*pan
    }else{
      cam.lookAt(cx,cy+.72,cz)
      fov=Math.min(72,14+220/Math.max(range,2))
    }
  }else{
    const rigs={
      '领航':[7.8+drift,-2.2,1.18+.28*drift,31],
      '追随':[-8.6,1.35*drift,2.65,40],
      '车头特写':[4.56+.4*drift,.84+.34*drift,.65+.12*drift,34],
      '侧后特写':[-4.4,-2.25+.36*drift,1.02,37],
      '俯拍':[-10,2.8*drift,6.7,43]
    }
    const [forward,side,h,lens]=rigs[shot.name]??rigs['追随']
    const station=s+forward*Math.cos(angle)-side*Math.sin(angle)
    const lateral=cx+forward*Math.sin(angle)+side*Math.cos(angle)-x(station)
    cam.position.set(x(station)+Math.max(-4.45,Math.min(4.45,lateral)),y(station)+h,-station)
    const focus=shot.name==='车头特写'?1.5:shot.name==='侧后特写'?-1.1:0
    cam.lookAt(cx+focus*Math.sin(heading),y(s+focus*Math.cos(heading))+.72,cz-focus*Math.cos(heading))
    fov=lens
  }
  cam.fov=Math.min(105,2*Math.atan(Math.tan(fov*Math.PI/360)*Math.max(1,1.6/cam.aspect))*180/Math.PI)
  cam.updateProjectionMatrix()
  return {gain,doppler}
}
